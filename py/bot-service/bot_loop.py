"""
bot_loop.py — Python bot's service-to-service event-driven loop.

This module implements the complete bot participation cycle:

    1. Subscribe to WatchRoom on the Go chat server (server streaming)
    2. For each incoming message, call ModerateMessage locally
    3. If the message is clean, send an auto-reply via SendMessage (unary)

This demonstrates:
  - A Python service acting as a consumer of a Go service's stream
  - Processing each stream event and taking action (another RPC call)
  - Graceful shutdown when the stream ends or a signal fires

Pattern name: "event-driven service-to-service loop"
This is the pub/sub pattern over gRPC: Go server is the broker,
Python bot is a subscriber that also produces new events.
"""

import sys
import os
import threading
import time

sys.path.insert(0, os.path.join(os.path.dirname(__file__), '..', 'gen'))
sys.path.insert(0, os.path.dirname(__file__))

import grpc
from google.protobuf import timestamp_pb2

from chat import chat_pb2, chat_pb2_grpc
from bot  import bot_pb2
from auth import issue_token, client_channel_credentials
from config import CHANNEL_OPTIONS
from observability import log
from server import BotServicer, stats


class BotEventLoop:
    """
    Connects to the Go chat server, watches a room, and auto-replies to messages.

    This is a long-lived loop meant to run in a background thread.
    Call stop() to request a clean shutdown.
    """

    def __init__(self, go_server_addr: str, room_id: str):
        self._addr    = go_server_addr
        self._room_id = room_id
        self._stop    = threading.Event()
        self._svc     = BotServicer()

    def run(self):
        """Main loop — blocks until stop() is called or an error occurs."""
        log.info("bot loop starting", extra={"room": self._room_id})

        token = issue_token("py-bot-loop", ["service"], ttl_seconds=3600)
        creds = client_channel_credentials(token)

        while not self._stop.is_set():
            try:
                self._run_once(creds, token)
            except grpc.RpcError as e:
                if self._stop.is_set():
                    break
                log.warning("bot loop RPC error, reconnecting in 2s",
                            extra={"code": e.code().name, "detail": e.details()})
                time.sleep(2)
            except Exception as e:
                log.error("bot loop unexpected error", extra={"error": str(e)})
                time.sleep(2)

        log.info("bot loop stopped")

    def _run_once(self, creds, token):
        """Open a WatchRoom stream and process each message."""
        if creds:
            channel = grpc.secure_channel(self._addr, creds, options=CHANNEL_OPTIONS)
        else:
            channel = grpc.insecure_channel(self._addr, options=CHANNEL_OPTIONS)

        with channel:
            stub = chat_pb2_grpc.ChatServiceStub(channel)
            auth_meta = [("authorization", f"Bearer {token}")]

            log.info("bot loop watching room", extra={"room": self._room_id})

            # Subscribe to live messages — this is a server-streaming RPC.
            # The for-loop blocks on each iteration until a message arrives.
            stream = stub.WatchRoom(
                chat_pb2.WatchRoomRequest(
                    room_id=self._room_id,
                    viewer_id="py-bot-loop",
                ),
                metadata=auth_meta,
                # No timeout — we want to watch indefinitely.
            )

            for msg in stream:
                if self._stop.is_set():
                    stream.cancel()
                    return

                log.info("bot loop received message",
                         extra={"msg_id": msg.id, "sender": msg.sender_id})

                self._handle(stub, auth_meta, msg)

    def _handle(self, stub, auth_meta, msg: chat_pb2.Message):
        """
        Process one message: moderate it, then optionally auto-reply.

        This is the full service-to-service event pattern:
          1. Receive event (msg from WatchRoom stream)
          2. Call own logic (moderate)
          3. Produce new event (send reply back to Go server via SendMessage)
        """
        # Step 1: Run moderation locally (call our own BotServicer directly).
        from bot import bot_pb2
        result = self._svc.ModerateMessage(
            bot_pb2.ModerateRequest(message=msg),
            _NoopContext(),
        )

        if result.verdict == bot_pb2.VERDICT_BLOCKED:
            log.warning("bot loop blocked message",
                        extra={"msg_id": msg.id, "reason": result.reason})
            # In a real system: call an admin API to remove the message.
            return

        # Step 2: Auto-reply if the message was not from the bot itself.
        if msg.sender_id.startswith("py-bot"):
            return  # avoid infinite echo loop

        ts = timestamp_pb2.Timestamp()
        ts.GetCurrentTime()

        try:
            resp = stub.SendMessage(
                chat_pb2.SendMessageRequest(
                    room_id=msg.room_id,
                    sender_id="py-bot-loop",
                    content=chat_pb2.MessageContent(
                        text=f"[bot] got your message (verdict={bot_pb2.Verdict.Name(result.verdict)})"
                    ),
                ),
                metadata=auth_meta,
                timeout=3,
            )
            log.info("bot loop sent auto-reply",
                     extra={"reply_id": resp.message_id, "in_reply_to": msg.id})
        except grpc.RpcError as e:
            log.warning("bot loop reply failed",
                        extra={"code": e.code().name, "detail": e.details()})

    def stop(self):
        self._stop.set()


class _NoopContext:
    """Minimal mock context for calling BotServicer directly."""
    def invocation_metadata(self): return []
    def is_active(self): return True
    def abort(self, code, msg): raise Exception(f"abort {code}: {msg}")
    def set_trailing_metadata(self, _): pass


def run_in_background(go_server_addr: str, room_id: str) -> BotEventLoop:
    """Start the bot loop in a daemon thread. Returns the loop so you can stop() it."""
    loop = BotEventLoop(go_server_addr, room_id)
    t = threading.Thread(target=loop.run, daemon=True, name="bot-event-loop")
    t.start()
    return loop


if __name__ == "__main__":
    # Standalone demo: watch a room passed as CLI arg.
    room_id = sys.argv[1] if len(sys.argv) > 1 else "room-demo"
    loop = BotEventLoop("localhost:50051", room_id)
    try:
        loop.run()
    except KeyboardInterrupt:
        loop.stop()
