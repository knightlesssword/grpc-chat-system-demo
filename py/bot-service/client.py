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

import time
import uuid
import grpc
from chat import chat_pb2, chat_pb2_grpc
from bot  import bot_pb2,  bot_pb2_grpc
from config import CHANNEL_OPTIONS


def demo_chat_service():
    """Calls the Go ChatService as a gRPC client from Python."""
    print("\n── Python → Go Chat Server ──────────────────────────────")

    # grpc.insecure_channel() is the Python equivalent of grpc.NewClient() in Go.
    # It returns a channel object that must be closed (or used as a context manager).
    with grpc.insecure_channel("localhost:50051", options=CHANNEL_OPTIONS) as channel:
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

    with grpc.insecure_channel("localhost:50052", options=CHANNEL_OPTIONS) as channel:
        stub = bot_pb2_grpc.BotServiceStub(channel)

        # ── GetBotStats (unary) ───────────────────────────────────────────────
        stats = stub.GetBotStats(bot_pb2.BotStatsRequest(), timeout=3)
        print(f"GetBotStats → checked={stats.messages_checked} flagged={stats.messages_flagged}")

        # ── StreamBotEvents — server streaming ───────────────────────────────
        # stub.StreamBotEvents() returns an iterator. Each iteration blocks
        # until the next message arrives from the server.
        print("StreamBotEvents → receiving stream:")
        for event in stub.StreamBotEvents(bot_pb2.BotEventRequest(room_id=""), timeout=10):
            print(f"  event: type={bot_pb2.BotEventType.Name(event.type)} detail={event.detail}")


def demo_server_stream(room_id: str):
    """
    Python consuming a server-streaming RPC from the Go chat server.

    WatchRoom keeps the HTTP/2 stream open. The Python for-loop blocks on
    each iteration until a message arrives or the timeout expires.
    """
    print("\n── Python → Go: WatchRoom (server streaming) ────────────")
    with grpc.insecure_channel("localhost:50051", options=CHANNEL_OPTIONS) as channel:
        stub = chat_pb2_grpc.ChatServiceStub(channel)

        # timeout= applies to the whole stream lifetime, not per message.
        stream = stub.WatchRoom(
            chat_pb2.WatchRoomRequest(room_id=room_id, viewer_id="py-watcher"),
            timeout=8,
        )
        count = 0
        try:
            for msg in stream:
                # Each iteration is one server-pushed message.
                print(f"  WatchRoom ← msg id={msg.id} sender={msg.sender_id}")
                count += 1
                if count >= 3:
                    # Cancelling mid-stream: call stream.cancel() to tell the
                    # server we're done. Server sees ctx.Done() fire.
                    stream.cancel()
                    break
        except grpc.RpcError as e:
            if e.code() == grpc.StatusCode.CANCELLED:
                print("  WatchRoom: cancelled by client (expected)")
            else:
                print(f"  WatchRoom error: {e.code()} {e.details()}")
        print(f"  WatchRoom: received {count} messages")


def _chunk_generator(file_id: str, data: bytes, chunk_size: int = 8):
    """
    Generator that yields FileChunk messages.

    Client-streaming RPCs accept any iterable/generator — Python sends chunks
    lazily rather than buffering the entire file in memory.
    """
    total = len(data)
    seq = 0
    for offset in range(0, total, chunk_size):
        chunk = data[offset:offset + chunk_size]
        is_last = (offset + chunk_size) >= total
        yield chat_pb2.FileChunk(
            file_id=file_id,
            seq=seq,
            data=chunk,
            is_last=is_last,
        )
        seq += 1


def demo_client_stream():
    """
    Python performing a client-streaming RPC to the Go chat server.

    UploadFile: client streams many chunks → server returns one result.
    The stub accepts a generator, so we never hold the whole file in memory.
    """
    print("\n── Python → Go: UploadFile (client streaming) ──────────")
    with grpc.insecure_channel("localhost:50051", options=CHANNEL_OPTIONS) as channel:
        stub = chat_pb2_grpc.ChatServiceStub(channel)

        fake_file = b"Hello, this is a fake file payload for the upload demo!"
        chunks = list(_chunk_generator("py-file-001", fake_file))
        print(f"  Sending {len(chunks)} chunks ({len(fake_file)} bytes total)")

        # Pass the iterable directly — gRPC serialises and sends each item.
        result = stub.UploadFile(iter(chunks), timeout=5)
        print(f"  UploadFile ← file_id={result.file_id} chunks={result.chunks_received} bytes={result.total_bytes}")


def _chat_sender(messages: list):
    """Generator that yields ChatMessage objects with a short delay between each."""
    import time
    from google.protobuf import timestamp_pb2
    for text in messages:
        ts = timestamp_pb2.Timestamp()
        ts.GetCurrentTime()
        yield chat_pb2.ChatMessage(
            room_id="",    # room_id is set per-call via the first message in Go
            sender_id="py-chat-user",
            text=text,
            sent_at=ts,
        )
        time.sleep(0.3)


def demo_bidi_stream(room_id: str):
    """
    Python performing a bidirectional streaming RPC with the Go chat server.

    Chat: both sides send independently.
    In Python, passing a generator handles the send side; iterating the stub
    call handles the receive side. For true concurrency, use threads.
    """
    print("\n── Python → Go: Chat (bidirectional streaming) ──────────")
    import threading
    from google.protobuf import timestamp_pb2

    with grpc.insecure_channel("localhost:50051", options=CHANNEL_OPTIONS) as channel:
        stub = chat_pb2_grpc.ChatServiceStub(channel)

        outgoing = [
            chat_pb2.ChatMessage(room_id=room_id, sender_id="py-chat-user",
                                  text="Hi from Python!", sent_at=_now_ts()),
            chat_pb2.ChatMessage(room_id=room_id, sender_id="py-chat-user",
                                  text="bidi streaming works!", sent_at=_now_ts()),
        ]

        # Python gRPC bidi: pass a generator for sends, iterate the call for receives.
        # Both happen in the same call — the generator drives sending while
        # the for-loop drives receiving.
        stream = stub.Chat(iter(outgoing), timeout=8)

        try:
            for msg in stream:
                print(f"  Chat ← sender={msg.sender_id} text={msg.text!r}")
        except grpc.RpcError as e:
            if e.code() not in (grpc.StatusCode.CANCELLED, grpc.StatusCode.OK):
                print(f"  Chat error: {e.code()} {e.details()}")

        print("  Chat: stream ended")


def _now_ts():
    from google.protobuf import timestamp_pb2
    ts = timestamp_pb2.Timestamp()
    ts.GetCurrentTime()
    return ts


def demo_flow_control(room_id: str):
    """
    Demonstrates flow control from the Python client side.

    Two patterns:
      1. Slow consumer on WatchRoom — reads with a sleep, observing that the
         server's hub drops messages once the subscriber buffer fills.
      2. Early break — client stops iterating a server stream mid-way; gRPC
         sends RST_STREAM to the server which triggers context.is_active()=False.

    ── How Python gRPC handles backpressure ─────────────────────────────────
    Python gRPC runs the receive loop in a background C thread. The iterator
    you loop over in Python buffers received messages internally. When that
    internal buffer is full (because Python is sleeping), the C layer stops
    issuing WINDOW_UPDATE frames and the server's send blocks at the HTTP/2
    layer. So the backpressure chain is:

      slow Python for-loop
        → internal recv buffer full
          → no WINDOW_UPDATE sent
            → server Send() blocks (HTTP/2 window exhausted)
              → server generator pauses at yield
    """
    print("\n── Python flow control demo ──────────────────────────────")
    with grpc.insecure_channel("localhost:50051", options=CHANNEL_OPTIONS) as channel:
        stub = chat_pb2_grpc.ChatServiceStub(channel)

        # Pattern 1: slow consumer — sleep 100ms per message.
        print("  Pattern 1: slow consumer (100ms per message, max 5)")
        stream = stub.WatchRoom(
            chat_pb2.WatchRoomRequest(room_id=room_id, viewer_id="py-slow"),
            timeout=10,
        )
        count = 0
        try:
            for msg in stream:
                count += 1
                print(f"    received msg #{count} id={msg.id}")
                time.sleep(0.1)   # slow processing
                if count >= 5:
                    # Pattern 2: break early — sends RST_STREAM to server.
                    # Server's stream.Context().Done() fires; WatchRoom exits.
                    print("  Pattern 2: breaking early (RST_STREAM sent to server)")
                    stream.cancel()
                    break
        except grpc.RpcError as e:
            if e.code() == grpc.StatusCode.CANCELLED:
                pass   # expected after stream.cancel()
            else:
                print(f"  stream error: {e.code().name}")
        print(f"  slow consumer received {count} messages before early exit")


def demo_error_handling():
    """
    Demonstrates structured gRPC error inspection in Python.

    Every gRPC error is a grpc.RpcError. The key methods:
      e.code()    → grpc.StatusCode enum  (compare with grpc.StatusCode.NOT_FOUND)
      e.details() → str                   (the message string from the server)

    For rich errors with proto details, you need grpcio-status:
      from grpc_status import rpc_status
      st = rpc_status.from_call(e)  → google.rpc.Status proto
      for detail in st.details:     → unpack Any messages

    We demonstrate the common patterns without grpcio-status for simplicity.
    """
    print("\n── Python error handling demo ────────────────────────────")
    with grpc.insecure_channel("localhost:50051", options=CHANNEL_OPTIONS) as channel:
        stub = chat_pb2_grpc.ChatServiceStub(channel)

        cases = [
            ("CreateRoom empty name",  lambda: stub.CreateRoom(
                chat_pb2.CreateRoomRequest(name=""), timeout=3)),
            ("GetRoom bad id",         lambda: stub.GetRoom(
                chat_pb2.GetRoomRequest(room_id="nope"), timeout=3)),
            ("GetUser unknown",        lambda: stub.GetUser(
                chat_pb2.GetUserRequest(user_id="ghost"), timeout=3)),
            ("SendMessage no sender",  lambda: stub.SendMessage(
                chat_pb2.SendMessageRequest(room_id="r", sender_id=""), timeout=3)),
        ]

        for label, call in cases:
            try:
                call()
                print(f"  {label:<30} → OK (unexpected)")
            except grpc.RpcError as e:
                # e.code() is a grpc.StatusCode enum value.
                # e.details() is the human-readable message string.
                print(f"  {label:<30} → {e.code().name}: {e.details()}")


def demo_deadline():
    """
    Demonstrates per-call deadlines (timeout=) in Python gRPC.

    timeout= is in seconds. The deadline is propagated to the server inside
    the grpc-timeout HTTP/2 header so the server can honour it too.
    """
    print("\n── Python deadline demo ──────────────────────────────────")
    with grpc.insecure_channel("localhost:50051", options=CHANNEL_OPTIONS) as channel:
        stub = chat_pb2_grpc.ChatServiceStub(channel)

        # Tiny timeout — will almost certainly expire.
        try:
            stub.GetRoom(chat_pb2.GetRoomRequest(room_id="any"), timeout=0.001)
        except grpc.RpcError as e:
            print(f"  timeout=0.001s → {e.code().name}: {e.details()}")

        # Reasonable timeout.
        try:
            stub.GetUser(chat_pb2.GetUserRequest(user_id="user-1"), timeout=3)
            print("  timeout=3s → OK")
        except grpc.RpcError as e:
            print(f"  timeout=3s → {e.code().name}")


def demo_metadata(room_id: str):
    """
    Demonstrates attaching outgoing metadata to a call and reading trailers.

    In Python:
      metadata=[(key, value), ...]  attaches call headers (sent to server).
      call.trailing_metadata()      reads trailers after the call completes.

    For unary calls the trailing_metadata() is on the RpcError or the future.
    The cleanest way is to use the stub's .with_call() variant which returns
    (response, call) — the call object has .trailing_metadata().
    """
    print("\n── Python metadata demo ──────────────────────────────────")
    with grpc.insecure_channel("localhost:50051", options=CHANNEL_OPTIONS) as channel:
        stub = chat_pb2_grpc.ChatServiceStub(channel)

        # Attach outgoing metadata: list of (key, value) tuples.
        # Keys must be lowercase; binary keys end in "-bin".
        outgoing_meta = [
            ("x-request-id", str(uuid.uuid4())),
            ("x-room-id",    room_id),
        ]

        # with_call() returns (response, grpc.Call).
        # The Call object exposes .initial_metadata() and .trailing_metadata().
        resp, call = stub.SendMessage.with_call(
            chat_pb2.SendMessageRequest(
                room_id=room_id,
                sender_id="user-2",
                content=chat_pb2.MessageContent(text="py metadata demo"),
            ),
            timeout=3,
            metadata=outgoing_meta,
        )
        print(f"  SendMessage → message_id={resp.message_id}")

        # Read trailers the server set via grpc.SetTrailer(ctx, ...).
        for k, v in call.trailing_metadata():
            print(f"  trailer {k} = {v}")


if __name__ == "__main__":
    import sys
    demo_chat_service()
    demo_bot_service()
    demo_error_handling()
    demo_deadline()

    # Streaming + metadata demos require a room_id.
    # Pass one on the command line:  venv/Scripts/python bot-service/client.py <room-id>
    room_id = sys.argv[1] if len(sys.argv) > 1 else ""
    if room_id:
        demo_metadata(room_id)
        demo_client_stream()
        demo_server_stream(room_id)
        demo_bidi_stream(room_id)
        demo_flow_control(room_id)
