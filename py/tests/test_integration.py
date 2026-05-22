"""
test_integration.py — integration tests against a real in-process Python gRPC server.

Unlike unit tests, these start the actual BotService gRPC server on a random
port (":0") and call it through a real gRPC channel. This tests the full stack:
servicer → interceptors → serialisation → channel → deserialisation.

Python equivalent of Go's TestMain + bufconn pattern:
    - setUpClass: start server on port 0, create shared client
    - tearDownClass: stop server, close channel

Run with:
    cd py
    venv/Scripts/python -m pytest tests/test_integration.py -v
"""

import sys
import os
import threading
import time
import unittest
from concurrent import futures

sys.path.insert(0, os.path.join(os.path.dirname(__file__), '..', 'gen'))
sys.path.insert(0, os.path.join(os.path.dirname(__file__), '..', 'bot-service'))

import grpc
from bot import bot_pb2, bot_pb2_grpc
from chat import chat_pb2
from google.protobuf import timestamp_pb2

from server import BotServicer, stats
from auth import JWT_SECRET, issue_token
from interceptor import AuthInterceptor, LoggingInterceptor


class TestBotServiceIntegration(unittest.TestCase):
    """
    Integration tests: real gRPC server + real channel, no mocks.

    The server includes the full interceptor chain (auth + logging) so
    we also implicitly test that the interceptors don't break normal calls.
    """

    _server = None
    _channel = None
    _stub = None

    @classmethod
    def setUpClass(cls):
        # Start a real BotService server.
        # add_insecure_port("[::]:0") lets the OS pick a free port.
        cls._server = grpc.server(
            futures.ThreadPoolExecutor(max_workers=4),
            interceptors=[AuthInterceptor(JWT_SECRET), LoggingInterceptor()],
        )
        bot_pb2_grpc.add_BotServiceServicer_to_server(BotServicer(), cls._server)
        port = cls._server.add_insecure_port("[::]:0")
        cls._server.start()

        # Issue a valid JWT for all test calls.
        token = issue_token("test-user", ["member"])

        # Connect a client with the token in metadata for every call.
        cls._channel = grpc.insecure_channel(f"localhost:{port}")
        cls._stub = bot_pb2_grpc.BotServiceStub(cls._channel)
        cls._token = token

    @classmethod
    def tearDownClass(cls):
        cls._channel.close()
        cls._server.stop(grace=0)

    def _meta(self):
        """Return auth metadata for each call."""
        return [("authorization", f"Bearer {self._token}")]

    def test_get_bot_stats_authenticated(self):
        resp = self._stub.GetBotStats(
            bot_pb2.BotStatsRequest(),
            metadata=self._meta(),
            timeout=3,
        )
        # Just verify the response has the expected fields.
        self.assertIsNotNone(resp.messages_checked)
        self.assertIsNotNone(resp.since)

    def test_moderate_clean_message(self):
        ts = timestamp_pb2.Timestamp()
        ts.GetCurrentTime()
        msg = chat_pb2.Message(
            id="integ-msg-001",
            room_id="room-test",
            sender_id="user-1",
            content=chat_pb2.MessageContent(text="hello world"),
            sent_at=ts,
        )
        result = self._stub.ModerateMessage(
            bot_pb2.ModerateRequest(message=msg),
            metadata=self._meta(),
            timeout=3,
        )
        self.assertEqual(result.verdict, bot_pb2.VERDICT_CLEAN)
        self.assertEqual(result.message_id, "integ-msg-001")

    def test_moderate_blocked_message(self):
        ts = timestamp_pb2.Timestamp()
        ts.GetCurrentTime()
        msg = chat_pb2.Message(
            id="integ-msg-002",
            room_id="room-test",
            sender_id="user-1",
            content=chat_pb2.MessageContent(text="buy spam now"),
            sent_at=ts,
        )
        result = self._stub.ModerateMessage(
            bot_pb2.ModerateRequest(message=msg),
            metadata=self._meta(),
            timeout=3,
        )
        self.assertEqual(result.verdict, bot_pb2.VERDICT_BLOCKED)

    def test_unauthenticated_call_rejected(self):
        """Call without a token must return UNAUTHENTICATED."""
        with self.assertRaises(grpc.RpcError) as ctx:
            self._stub.GetBotStats(
                bot_pb2.BotStatsRequest(),
                metadata=[],   # no auth header
                timeout=3,
            )
        self.assertEqual(ctx.exception.code(), grpc.StatusCode.UNAUTHENTICATED)

    def test_invalid_token_rejected(self):
        """Call with a tampered token must return UNAUTHENTICATED."""
        with self.assertRaises(grpc.RpcError) as ctx:
            self._stub.GetBotStats(
                bot_pb2.BotStatsRequest(),
                metadata=[("authorization", "Bearer this.is.not.valid")],
                timeout=3,
            )
        self.assertEqual(ctx.exception.code(), grpc.StatusCode.UNAUTHENTICATED)

    def test_stream_bot_events(self):
        """Server streaming: should receive events without error."""
        events = list(self._stub.StreamBotEvents(
            bot_pb2.BotEventRequest(room_id="room-1"),
            metadata=self._meta(),
            timeout=10,
        ))
        self.assertEqual(len(events), 10)
        self.assertTrue(all(e.room_id == "room-1" for e in events))

    def test_contract_moderation_result_fields(self):
        """Contract: ModerationResult must always set message_id and verdict."""
        ts = timestamp_pb2.Timestamp()
        ts.GetCurrentTime()
        msg = chat_pb2.Message(
            id="contract-check-001",
            room_id="r",
            sender_id="u",
            content=chat_pb2.MessageContent(text="fine"),
            sent_at=ts,
        )
        result = self._stub.ModerateMessage(
            bot_pb2.ModerateRequest(message=msg),
            metadata=self._meta(),
            timeout=3,
        )
        self.assertNotEqual(result.message_id, "",
                            "contract: message_id must not be empty")
        self.assertNotEqual(result.verdict, bot_pb2.VERDICT_UNSPECIFIED,
                            "contract: verdict must not be UNSPECIFIED")


if __name__ == "__main__":
    unittest.main()
