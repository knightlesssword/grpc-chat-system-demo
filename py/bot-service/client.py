"""
client.py — standalone Python client that exercises both services.

Run with: venv/Scripts/python bot-service/client.py

Requires both servers to be running:
  Terminal 1: venv/Scripts/python bot-service/server.py
  Terminal 2: (from go/) go run ./chat-server/main.go
"""

import sys
import os
# gen/ must be on sys.path — see server.py comment for explanation.
sys.path.insert(0, os.path.join(os.path.dirname(__file__), '..', 'gen'))

import grpc
from chat import chat_pb2, chat_pb2_grpc
from bot  import bot_pb2,  bot_pb2_grpc


def demo_chat_service():
    """Calls the Go ChatService as a gRPC client from Python."""
    print("\n── Python → Go Chat Server ──────────────────────────────")

    # grpc.insecure_channel() is the Python equivalent of grpc.NewClient() in Go.
    # It returns a channel object that must be closed (or used as a context manager).
    with grpc.insecure_channel("localhost:50051") as channel:
        stub = chat_pb2_grpc.ChatServiceStub(channel)

        # ── CreateRoom (unary) ────────────────────────────────────────────────
        room = stub.CreateRoom(
            chat_pb2.CreateRoomRequest(
                name="python-client-room",
                type=chat_pb2.ROOM_TYPE_PUBLIC,
                config=chat_pb2.RoomConfig(max_members=50, allow_bots=True, moderation_on=False),
            ),
            timeout=3,
        )
        print(f"CreateRoom → id={room.id} name={room.name}")

        # ── GetRoom (unary) ───────────────────────────────────────────────────
        fetched = stub.GetRoom(chat_pb2.GetRoomRequest(room_id=room.id), timeout=3)
        print(f"GetRoom   → id={fetched.id} name={fetched.name}")

        # ── GetUser (unary) ───────────────────────────────────────────────────
        user = stub.GetUser(chat_pb2.GetUserRequest(user_id="user-1"), timeout=3)
        print(f"GetUser   → id={user.id} username={user.username}")

        # ── SendMessage (unary) ───────────────────────────────────────────────
        resp = stub.SendMessage(
            chat_pb2.SendMessageRequest(
                room_id=room.id,
                sender_id="user-1",
                content=chat_pb2.MessageContent(text="Hello from Python!"),
            ),
            timeout=3,
        )
        print(f"SendMessage → message_id={resp.message_id} status={chat_pb2.MessageStatus.Name(resp.status)}")

        # ── Error handling demo ───────────────────────────────────────────────
        try:
            stub.GetRoom(chat_pb2.GetRoomRequest(room_id="does-not-exist"), timeout=3)
        except grpc.RpcError as e:
            # e.code() returns the gRPC status code enum.
            # e.details() returns the human-readable message string.
            print(f"GetRoom (bad id) → {e.code().name}: {e.details()}")


def demo_bot_service():
    """Calls the Python BotService as a gRPC client."""
    print("\n── Python → Python Bot Server ───────────────────────────")

    with grpc.insecure_channel("localhost:50052") as channel:
        stub = bot_pb2_grpc.BotServiceStub(channel)

        # ── GetBotStats (unary) ───────────────────────────────────────────────
        stats = stub.GetBotStats(bot_pb2.BotStatsRequest(), timeout=3)
        print(f"GetBotStats → checked={stats.messages_checked} flagged={stats.messages_flagged}")

        # ── StreamBotEvents (server streaming) ───────────────────────────────
        # stub.StreamBotEvents() returns an iterator. Each iteration blocks
        # until the next message arrives from the server.
        print("StreamBotEvents → receiving stream:")
        for event in stub.StreamBotEvents(bot_pb2.BotEventRequest(room_id=""), timeout=10):
            print(f"  event: type={bot_pb2.BotEventType.Name(event.type)} detail={event.detail}")


if __name__ == "__main__":
    demo_chat_service()
    demo_bot_service()
