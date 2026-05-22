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

import time
from concurrent import futures
from datetime import datetime, timezone

import grpc
from google.protobuf import timestamp_pb2

from bot import bot_pb2, bot_pb2_grpc
from chat import chat_pb2
from config import SERVER_OPTIONS, CHANNEL_OPTIONS
from metadata import extract_incoming, set_trailer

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

        'stream' in the proto means the server returns a generator/iterator
        in Python instead of a single return value.
        The client reads until this generator is exhausted or it cancels.
        """
        room_filter = request.room_id  # empty = all rooms
        print(f"[BotService] StreamBotEvents subscriber connected room_filter={room_filter!r}")

        # Simulate a stream of events. In a real service this would block on a
        # queue. Here we emit 5 synthetic events then close.
        for i in range(5):
            # context.is_active() returns False if the client cancelled.
            if not context.is_active():
                print("[BotService] StreamBotEvents: client cancelled")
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
            yield event
            time.sleep(0.5)  # simulate events arriving over time

        print("[BotService] StreamBotEvents: stream complete")


# ── Server startup ────────────────────────────────────────────────────────────

def serve():
    # ThreadPoolExecutor: Python's gRPC server runs each RPC in a thread from
    # this pool. max_workers controls max concurrency.
    # options= applies the HTTP/2 keepalive and message-size settings.
    server = grpc.server(
        futures.ThreadPoolExecutor(max_workers=10),
        options=SERVER_OPTIONS,
    )

    bot_pb2_grpc.add_BotServiceServicer_to_server(BotServicer(), server)

    addr = "[::]:50052"
    server.add_insecure_port(addr)
    server.start()
    print(f"→ Bot gRPC server listening on {addr}")

    # Demo: call the Go chat server as a CLIENT from Python at startup.
    _demo_call_go_server()

    server.wait_for_termination()


def _demo_call_go_server():
    """
    Python acting as a gRPC CLIENT to the Go chat server.

    grpc.insecure_channel() creates a channel (connection) to the Go server.
    Phase 9 replaces this with a TLS-secured channel.
    """
    try:
        # with-block ensures the channel is closed when done.
        with grpc.insecure_channel("localhost:50051", options=CHANNEL_OPTIONS) as channel:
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
