"""
metadata.py — helpers for reading incoming metadata and writing trailers
in the Python gRPC server (BotService).

In Python gRPC:
  Incoming metadata  — context.invocation_metadata() returns a list of
                       (key, value) namedtuples on the server side.
  Response headers   — context.send_initial_metadata([(k, v), ...])
                       Must be called before any response is written.
  Trailers           — context.set_trailing_metadata([(k, v), ...])
                       Written automatically when the servicer method returns.
"""

import uuid


def extract_incoming(context):
    """Return a dict of incoming metadata key→value from the RPC context."""
    return {k: v for k, v in context.invocation_metadata()}


def set_response_header(context, **kwargs):
    """Send initial response metadata (headers) to the client."""
    pairs = [(k.replace("_", "-"), v) for k, v in kwargs.items()]
    context.send_initial_metadata(pairs)


def set_trailer(context, **kwargs):
    """Attach trailing metadata sent when the servicer method returns."""
    pairs = [(k.replace("_", "-"), v) for k, v in kwargs.items()]
    context.set_trailing_metadata(pairs)
