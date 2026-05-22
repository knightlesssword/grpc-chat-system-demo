"""
config.py — HTTP/2 channel and server options for the Python bot service.

Python gRPC exposes HTTP/2 knobs as a list of (key, value) tuples passed to
grpc.server(options=[...]) and grpc.insecure_channel(options=[...]).

The option key strings are defined by the underlying C-core library (grpc-core).
Reference: https://grpc.github.io/grpc/core/group__grpc__arg__keys.html

── How keepalive works on the Python side ────────────────────────────────────

Python gRPC uses the same C-core as the Go library under the hood, so the
semantics are identical — only the API shape differs:
  Go:   grpc.KeepaliveParams(keepalive.ServerParameters{Time: 20*time.Second})
  Py:   ("grpc.keepalive_time_ms", 20_000)

── Flow control / window size ────────────────────────────────────────────────

GRPC_ARG_HTTP2_STREAM_INITIAL_WINDOW_SIZE  — per-stream flow-control window.
  Default: 65535 bytes (HTTP/2 spec minimum).
  gRPC raises this to ~1MB internally; you can raise further for high-throughput
  streaming where many large frames are in flight simultaneously.

GRPC_ARG_HTTP2_BDP_PROBE — Bandwidth-Delay Product probing.
  When 1 (default), gRPC automatically adjusts the flow-control window based
  on measured throughput. Disable (set 0) only for predictable latency testing.
"""

# ── Server options ────────────────────────────────────────────────────────────

SERVER_OPTIONS = [
    # Message size limits (bytes). Must match or exceed client limits.
    ("grpc.max_receive_message_length", 16 * 1024 * 1024),  # 16 MB
    ("grpc.max_send_message_length",    16 * 1024 * 1024),  # 16 MB

    # Keepalive: server sends a PING after this many ms of inactivity.
    ("grpc.keepalive_time_ms",    20_000),   # 20 seconds
    # Keepalive: close connection if no PING ack within this many ms.
    ("grpc.keepalive_timeout_ms",  5_000),   # 5 seconds
    # Allow keepalive PINGs even when there are no active RPCs.
    ("grpc.keepalive_permit_client_without_calls", 1),

    # Enforcement: reject client PINGs more frequent than this (ms).
    # Prevents a misbehaving client from flooding the server with PINGs.
    ("grpc.http2.min_recv_ping_interval_without_data_ms", 10_000),  # 10 seconds

    # HTTP/2 flow-control window per stream (bytes).
    # Raise this for high-throughput streaming to reduce WINDOW_UPDATE round-trips.
    ("grpc.http2.stream_initial_window_size", 1 * 1024 * 1024),   # 1 MB per stream
    ("grpc.http2.bdp_probe", 1),  # enable BDP probing (auto-tune window size)
]

# ── Compression ──────────────────────────────────────────────────────────────
# In Python gRPC, compression is passed as a separate kwarg, not in options=[].
#
#   Server: grpc.server(..., compression=grpc.Compression.Gzip)
#   Channel: grpc.insecure_channel(addr, compression=grpc.Compression.Gzip)
#   Per-call: stub.Method(req, compression=grpc.Compression.Gzip)
#
# grpc.Compression.NoCompression  — no compression (default)
# grpc.Compression.Deflate        — deflate
# grpc.Compression.Gzip           — gzip (most common)
#
# Same as Go: gzip is good for large payloads (>1KB), overhead for small ones.
# The grpc.Compression enum is imported from the grpc package directly.
DEFAULT_COMPRESSION = None   # set to grpc.Compression.Gzip to enable globally

# ── Channel (client) options ──────────────────────────────────────────────────

CHANNEL_OPTIONS = [
    # Message size limits.
    ("grpc.max_receive_message_length", 16 * 1024 * 1024),
    ("grpc.max_send_message_length",    16 * 1024 * 1024),

    # Keepalive: client sends PING after this many ms of idle.
    ("grpc.keepalive_time_ms",    20_000),
    ("grpc.keepalive_timeout_ms",  5_000),
    # Keep sending PINGs even when there are no active RPCs (warm connection).
    ("grpc.keepalive_permit_client_without_calls", 1),

    # HTTP/2 window size.
    ("grpc.http2.stream_initial_window_size", 1 * 1024 * 1024),
    ("grpc.http2.bdp_probe", 1),
]
