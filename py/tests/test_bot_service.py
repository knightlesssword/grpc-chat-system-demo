"""
test_bot_service.py — unit tests for the Python BotService.

Unit tests here call the servicer methods directly (no gRPC overhead).
This tests the Python logic in isolation — equivalent to testing a Go
handler function without starting a server.

Run with:
    cd py
    venv/Scripts/python -m pytest tests/ -v
or:
    venv/Scripts/python -m unittest tests.test_bot_service -v
"""

import sys
import os
import unittest
from unittest.mock import MagicMock

# Make gen/ and bot-service/ importable.
sys.path.insert(0, os.path.join(os.path.dirname(__file__), '..', 'gen'))
sys.path.insert(0, os.path.join(os.path.dirname(__file__), '..', 'bot-service'))

from bot import bot_pb2
from chat import chat_pb2
from google.protobuf import timestamp_pb2

# Import the servicer without starting the server.
from server import BotServicer, stats


def _make_message(text: str, msg_id: str = "msg-001") -> chat_pb2.Message:
    """Helper to build a chat.Message proto."""
    ts = timestamp_pb2.Timestamp()
    ts.GetCurrentTime()
    return chat_pb2.Message(
        id=msg_id,
        room_id="room-test",
        sender_id="user-1",
        content=chat_pb2.MessageContent(text=text),
        sent_at=ts,
    )


def _mock_context():
    """A minimal mock of grpc.ServicerContext."""
    ctx = MagicMock()
    ctx.invocation_metadata.return_value = []
    ctx.is_active.return_value = True
    return ctx


class TestModerateMessage(unittest.TestCase):

    def setUp(self):
        self.svc = BotServicer()
        # Reset stats before each test so tests don't interfere.
        stats["checked"] = 0
        stats["flagged"]  = 0
        stats["blocked"]  = 0

    def test_clean_message(self):
        req = bot_pb2.ModerateRequest(message=_make_message("Hello world"))
        result = self.svc.ModerateMessage(req, _mock_context())
        self.assertEqual(result.verdict, bot_pb2.VERDICT_CLEAN)
        self.assertEqual(stats["checked"], 1)
        self.assertEqual(stats["blocked"], 0)

    def test_blocked_message(self):
        req = bot_pb2.ModerateRequest(message=_make_message("this is spam content"))
        result = self.svc.ModerateMessage(req, _mock_context())
        self.assertEqual(result.verdict, bot_pb2.VERDICT_BLOCKED)
        self.assertIn("blocked_word:spam", result.matched_rules)
        self.assertEqual(stats["blocked"], 1)

    def test_flagged_message(self):
        req = bot_pb2.ModerateRequest(message=_make_message("contains badword here"))
        result = self.svc.ModerateMessage(req, _mock_context())
        self.assertEqual(result.verdict, bot_pb2.VERDICT_FLAGGED)
        self.assertEqual(stats["flagged"], 1)

    def test_missing_message_id_aborts(self):
        """Server must abort with INVALID_ARGUMENT when message.id is empty."""
        ctx = _mock_context()
        req = bot_pb2.ModerateRequest(message=chat_pb2.Message(id=""))
        # context.abort() raises an exception in the real gRPC runtime.
        # Our mock's abort() is a MagicMock — we just verify it was called.
        self.svc.ModerateMessage(req, ctx)
        ctx.abort.assert_called_once()
        call_args = ctx.abort.call_args[0]
        import grpc
        self.assertEqual(call_args[0], grpc.StatusCode.INVALID_ARGUMENT)

    def test_stats_accumulate(self):
        """Multiple calls should accumulate in stats."""
        for i in range(5):
            req = bot_pb2.ModerateRequest(message=_make_message("hello", msg_id=f"msg-{i}"))
            self.svc.ModerateMessage(req, _mock_context())
        self.assertEqual(stats["checked"], 5)


class TestGetBotStats(unittest.TestCase):

    def setUp(self):
        self.svc = BotServicer()
        stats["checked"] = 10
        stats["flagged"]  = 2
        stats["blocked"]  = 1

    def test_returns_accumulated_stats(self):
        resp = self.svc.GetBotStats(bot_pb2.BotStatsRequest(), _mock_context())
        self.assertEqual(resp.messages_checked, 10)
        self.assertEqual(resp.messages_flagged, 2)
        self.assertEqual(resp.messages_blocked, 1)
        self.assertIsNotNone(resp.since)


class TestStreamBotEvents(unittest.TestCase):

    def test_yields_events_while_active(self):
        svc = BotServicer()
        ctx = _mock_context()
        ctx.is_active.return_value = True

        req = bot_pb2.BotEventRequest(room_id="room-1")
        events = list(svc.StreamBotEvents(req, ctx))

        self.assertEqual(len(events), 10)
        for e in events:
            self.assertEqual(e.room_id, "room-1")
            self.assertEqual(e.type, bot_pb2.BOT_EVENT_MESSAGE_FLAGGED)

    def test_stops_when_client_cancels(self):
        svc = BotServicer()
        ctx = _mock_context()
        # Simulate client cancel after 3 events.
        call_count = 0
        def is_active_side_effect():
            nonlocal call_count
            call_count += 1
            return call_count <= 3
        ctx.is_active.side_effect = is_active_side_effect

        req = bot_pb2.BotEventRequest(room_id="")
        events = list(svc.StreamBotEvents(req, ctx))

        # Should stop before yielding all 10.
        self.assertLess(len(events), 10)


if __name__ == "__main__":
    unittest.main()
