"""
server.py — Python Bot Service gRPC server.

This process is simultaneously:
  - a gRPC SERVER  (BotService on :50052)
  - a gRPC CLIENT  (calls the Go ChatService on :50051)

Run with: venv/Scripts/python bot-service/server.py
"""

import sys
import os
# Make py/gen importable regardless of where the script is run from.
# gen/ must be on sys.path because protoc generates "from chat import chat_pb2"
# (package-relative), not "from gen.chat import chat_pb2".
sys.path.insert(0, os.path.join(os.path.dirname(__file__), '..', 'gen'))

import signal
import time
from concurrent import futures
from datetime import datetime, timezone

import grpc
from google.protobuf import timestamp_pb2
from grpc_health.v1 import health, health_pb2, health_pb2_grpc

from bot import bot_pb2, bot_pb2_grpc
from chat import chat_pb2
from config import SERVER_OPTIONS, CHANNEL_OPTIONS
from auth import JWT_SECRET, issue_token, server_credentials, client_channel_credentials
from interceptor import LoggingInterceptor, AuthInterceptor
from metadata import extract_incoming, set_trailer
from observability import log, metrics, init_tracer

# ── In-memory counters ────────────────────────────────────────────────────────

stats = {
    "checked": 0,
    "flagged": 0,
    "blocked": 0,
    "since": datetime.now(timezone.utc),
}

# Words that trigger the moderation rules (demo only).
BLOCKED_WORDS = {"spam", "banned"}
FLAGGED_WORDS = {"badword"}


# ── Service implementation ────────────────────────────────────────────────────

class BotServicer(bot_pb2_grpc.BotServiceServicer):
    """
    Implements the BotService gRPC interface defined in bot.proto.

    In Python the generated base class is <ServiceName>Servicer.
    Every RPC method receives (request, context) where:
      - request  is the deserialized proto message
      - context  is the ServerContext — used to set status codes, read metadata, etc.
    """

    def ModerateMessage(self, request, context):
        """
        Unary RPC — Go chat server calls this before storing a message.

        request: bot_pb2.ModerateRequest  (contains a chat_pb2.Message)
        returns: bot_pb2.ModerationResult
        """
        # Read metadata the caller attached (e.g. x-request-id from Go).
        incoming = extract_incoming(context)
        req_id = incoming.get("x-request-id", "")
        if req_id:
            print(f"[BotService] ModerateMessage x-request-id={req_id}")

        # Validate input — return INVALID_ARGUMENT if the message is missing.
        # context.abort() raises an RpcError on the client with the given code.
        # It is the Python equivalent of returning status.Errorf(...) in Go.
        if not request.message.id:
            context.abort(grpc.StatusCode.INVALID_ARGUMENT, "message.id must not be empty")

        stats["checked"] += 1
        msg = request.message

        # Extract text from the oneof content field.
        text = ""
        if msg.content.HasField("text"):
            text = msg.content.text.lower()

        matched_rules = []
        verdict = bot_pb2.VERDICT_CLEAN

        for word in BLOCKED_WORDS:
            if word in text:
                matched_rules.append(f"blocked_word:{word}")
                verdict = bot_pb2.VERDICT_BLOCKED

        for word in FLAGGED_WORDS:
            if word in text and verdict != bot_pb2.VERDICT_BLOCKED:
                matched_rules.append(f"flagged_word:{word}")
                verdict = bot_pb2.VERDICT_FLAGGED

        if verdict == bot_pb2.VERDICT_BLOCKED:
            stats["blocked"] += 1
        elif verdict == bot_pb2.VERDICT_FLAGGED:
            stats["flagged"] += 1

        reason = ", ".join(matched_rules) if matched_rules else "ok"
        print(f"[BotService] ModerateMessage msg={msg.id} verdict={bot_pb2.Verdict.Name(verdict)} reason={reason}")

        # Attach trailing metadata — client can read this after the call returns.
        set_trailer(context, x_verdict=bot_pb2.Verdict.Name(verdict), x_rules_checked=str(len(matched_rules)))

        return bot_pb2.ModerationResult(
            message_id=msg.id,
            verdict=verdict,
            reason=reason,
            matched_rules=matched_rules,
        )

    def GetBotStats(self, request, context):
        """
        Unary RPC — returns accumulated moderation statistics.

        ── Python rich errors ────────────────────────────────────────────────
        Python grpcio does not yet expose a first-class WithDetails() API in
        the same way as Go. The standard approach is to use context.abort()
        for simple errors, or context.abort_with_status() with a Status object
        built from the google-rpc-status library for rich error payloads.

        For this project we demonstrate the common patterns:
          - context.abort(code, message)          → simple typed error
          - context.set_code() + context.set_details() → same, split across two calls
          - context.abort_with_status(status)     → for rich Status with details
                                                     (requires grpcio-status package)
        """
        print(f"[BotService] GetBotStats → {stats}")

        # Convert Python datetime to protobuf Timestamp.
        since_ts = timestamp_pb2.Timestamp()
        since_ts.FromDatetime(stats["since"])

        return bot_pb2.BotStatsResponse(
            messages_checked=stats["checked"],
            messages_flagged=stats["flagged"],
            messages_blocked=stats["blocked"],
            since=since_ts,
        )

    def StreamBotEvents(self, request, context):
        """
        Server streaming RPC — yields a live feed of bot events.

        ── Flow control in Python server streaming ───────────────────────────
        When the server yields a message, gRPC serialises it and writes it
        into the HTTP/2 send buffer. If the client is reading slowly, the
        buffer fills up and the yield call blocks — this is backpressure
        propagating from the client up through HTTP/2 to the server generator.

        Checking context.is_active() before each yield lets the server exit
        cleanly when the client cancels rather than continuing to generate
        events that will never be delivered.

        ── Message ordering ──────────────────────────────────────────────────
        Within this single stream, events are guaranteed to arrive at the
        client in the order they were yielded here. There is no reordering.
        """
        room_filter = request.room_id
        print(f"[BotService] StreamBotEvents subscriber connected room_filter={room_filter!r}")

        for i in range(10):
            # Always check is_active() before producing the next item.
            # If the client cancelled (RST_STREAM), we stop immediately instead
            # of computing and serialising a message that will be discarded.
            if not context.is_active():
                print("[BotService] StreamBotEvents: client cancelled — stopping generator")
                return

            ts = timestamp_pb2.Timestamp()
            ts.GetCurrentTime()

            event = bot_pb2.BotEvent(
                type=bot_pb2.BOT_EVENT_MESSAGE_FLAGGED,
                room_id=room_filter or "room-demo",
                detail=f"synthetic event #{i+1}",
                occurred_at=ts,
            )
            print(f"[BotService] StreamBotEvents: yielding event #{i+1}")

            # yield hands the message to gRPC's send machinery.
            # If the client's HTTP/2 receive window is full, this yield will
            # block until the client reads and sends a WINDOW_UPDATE frame.
            yield event

            # Controlled rate: 200ms between events.
            # In a real service you'd block on a queue.get() instead of sleep.
            time.sleep(0.2)

        print("[BotService] StreamBotEvents: stream complete")


# ── Server startup ────────────────────────────────────────────────────────────

def serve():
    # ── Initialise OTel tracer ──────────────────────────────────────────────────
    _tracer, _shutdown_tracer = init_tracer("bot-service")

    # ── Build server with interceptor chain ────────────────────────────────────
    # Order: AuthInterceptor (outermost) → LoggingInterceptor → handler
    # Auth runs first so unauthenticated calls are rejected before logging.
    server = grpc.server(
        futures.ThreadPoolExecutor(max_workers=10),
        options=SERVER_OPTIONS,
        interceptors=[AuthInterceptor(JWT_SECRET), LoggingInterceptor()],
    )

    # ── Register services ───────────────────────────────────────────────────────
    bot_pb2_grpc.add_BotServiceServicer_to_server(BotServicer(), server)

    # Health checking — same protocol as Go; grpcurl and proxies use this.
    # health.HealthServicer() is the standard implementation from grpcio-health-checking.
    health_servicer = health.HealthServicer()
    health_pb2_grpc.add_HealthServicer_to_server(health_servicer, server)
    health_servicer.set("", health_pb2.HealthCheckResponse.SERVING)
    health_servicer.set("bot.BotService", health_pb2.HealthCheckResponse.SERVING)

    addr = "[::]:50052"
    srv_creds = server_credentials()
    if srv_creds:
        server.add_secure_port(addr, srv_creds)
        print(f"→ Bot gRPC server listening on {addr} (mTLS)")
    else:
        server.add_insecure_port(addr)
        print(f"→ Bot gRPC server listening on {addr} (insecure — certs not found)")

    # ── Graceful shutdown on SIGINT / SIGTERM ───────────────────────────────────
    # signal.signal() registers a handler that runs in the main thread.
    # server.stop(grace=N) stops accepting new RPCs and waits up to N seconds
    # for in-flight RPCs to complete before closing connections.
    def _shutdown(signum, frame):
        log.info("shutdown signal received", extra={"signal": signum})
        metrics.print()          # dump call stats before exit
        _shutdown_tracer()       # flush OTel spans
        health_servicer.set("bot.BotService", health_pb2.HealthCheckResponse.NOT_SERVING)
        server.stop(grace=10)

    signal.signal(signal.SIGINT,  _shutdown)
    signal.signal(signal.SIGTERM, _shutdown)

    # Demo: call the Go chat server as a CLIENT from Python at startup.
    _demo_call_go_server()

    server.wait_for_termination()
    print("→ Bot service stopped cleanly")


def _demo_call_go_server():
    """
    Python acting as a gRPC CLIENT to the Go chat server.

    grpc.insecure_channel() creates a channel (connection) to the Go server.
    Phase 9 replaces this with a TLS-secured channel.
    """
    try:
        # with-block ensures the channel is closed when done.
        # Issue a token so this Python service can authenticate to the Go server.
        token = issue_token("py-bot-service", ["service"], ttl_seconds=3600)
        creds = client_channel_credentials(token)
        if creds:
            chan = grpc.secure_channel("localhost:50051", creds, options=CHANNEL_OPTIONS)
        else:
            chan = grpc.insecure_channel("localhost:50051", options=CHANNEL_OPTIONS)
        with chan as channel:
            from chat import chat_pb2_grpc
            stub = chat_pb2_grpc.ChatServiceStub(channel)

            # Create a room on the Go server from Python.
            # timeout= is the deadline in seconds — equivalent to context.WithTimeout in Go.
            room = stub.CreateRoom(
                chat_pb2.CreateRoomRequest(
                    name="bot-demo-room",
                    type=chat_pb2.ROOM_TYPE_PUBLIC,
                ),
                timeout=3,
            )
            print(f"[BotClient] Created room on Go server: id={room.id} name={room.name}")

    except grpc.RpcError as e:
        # grpc.RpcError exposes .code() and .details() for structured handling.
        print(f"[BotClient] Could not reach Go server: {e.code()} — {e.details()}")


if __name__ == "__main__":
    serve()
