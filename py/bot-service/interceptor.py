"""
interceptor.py — Python gRPC server interceptor for logging.

── Python interceptor API ────────────────────────────────────────────────────

Python gRPC uses a different shape from Go. There is no separate
StreamServerInterceptor — all calls go through a single interceptor class
that receives a `handler_call_details` object describing the method.

The interceptor must implement:
    intercept_service(continuation, handler_call_details) -> grpc.RpcMethodHandler

`continuation` is the next interceptor (or the actual handler) in the chain.
Call continuation(handler_call_details) to get the original handler, then wrap
its callable to inject your logic.

RpcMethodHandler has separate fields per call type:
    unary_unary       — unary RPC
    unary_stream      — server streaming
    stream_unary      — client streaming
    stream_stream     — bidirectional streaming

We wrap whichever field is set on the handler.

── Chaining multiple interceptors in Python ─────────────────────────────────

Python grpc.server() accepts a list of interceptors (applied left-to-right,
same as Go's ChainUnaryInterceptor). Pass them as:
    grpc.server(..., interceptors=[LoggingInterceptor(), AuthInterceptor()])
"""

import time
import grpc
import jwt as pyjwt
from metadata import extract_incoming
from observability import log, metrics


# ── Auth interceptor ──────────────────────────────────────────────────────────

# Methods that skip JWT validation.
_UNAUTH_METHODS = {
    "/grpc.health.v1.Health/Check",
    "/grpc.health.v1.Health/Watch",
}


class AuthInterceptor(grpc.ServerInterceptor):
    """
    Validates JWT Bearer tokens on every RPC except health checks.

    Python does not distinguish unary vs stream interceptors — the same
    intercept_service method handles all call types.
    """

    def __init__(self, secret: str):
        self._secret = secret

    def intercept_service(self, continuation, handler_call_details):
        method = handler_call_details.method
        if method in _UNAUTH_METHODS:
            return continuation(handler_call_details)

        handler = continuation(handler_call_details)
        if handler is None:
            return handler

        return self._wrap_with_auth(handler, method)

    def _wrap_with_auth(self, handler, method):
        """Wrap the handler to validate JWT before calling it."""

        def auth_wrapper(fn):
            def wrapper(request_or_iterator, context):
                # Extract Authorization header from incoming metadata.
                meta = dict(context.invocation_metadata())
                auth_header = meta.get("authorization", "")

                if not auth_header.startswith("Bearer "):
                    context.abort(
                        grpc.StatusCode.UNAUTHENTICATED,
                        "missing or malformed authorization header",
                    )

                token = auth_header[len("Bearer "):]
                try:
                    pyjwt.decode(token, self._secret, algorithms=["HS256"])
                except pyjwt.InvalidTokenError as e:
                    context.abort(grpc.StatusCode.UNAUTHENTICATED, f"invalid token: {e}")

                return fn(request_or_iterator, context)
            return wrapper

        rd = handler.request_deserializer
        rs = handler.response_serializer

        if handler.unary_unary:
            return grpc.unary_unary_rpc_method_handler(
                auth_wrapper(handler.unary_unary), request_deserializer=rd, response_serializer=rs)
        if handler.unary_stream:
            return grpc.unary_stream_rpc_method_handler(
                auth_wrapper(handler.unary_stream), request_deserializer=rd, response_serializer=rs)
        if handler.stream_unary:
            return grpc.stream_unary_rpc_method_handler(
                auth_wrapper(handler.stream_unary), request_deserializer=rd, response_serializer=rs)
        if handler.stream_stream:
            return grpc.stream_stream_rpc_method_handler(
                auth_wrapper(handler.stream_stream), request_deserializer=rd, response_serializer=rs)
        return handler


class LoggingInterceptor(grpc.ServerInterceptor):
    """Logs every RPC: method, duration, and outcome."""

    def intercept_service(self, continuation, handler_call_details):
        # Get the real handler from the next interceptor / actual implementation.
        handler = continuation(handler_call_details)
        if handler is None:
            return handler

        method = handler_call_details.method

        # Wrap whichever call-type function is present on the handler.
        # We use a helper to avoid duplicating the wrapping logic four times.
        return self._wrap(handler, method)

    def _wrap(self, handler, method):
        """Return a new RpcMethodHandler with callables wrapped.

        grpcio provides factory functions for each call type — use those
        instead of constructing RpcMethodHandler directly, which has changed
        across grpcio versions.
        """
        rd = handler.request_deserializer
        rs = handler.response_serializer

        if handler.unary_unary:
            fn = handler.unary_unary
            def _uu(req, ctx): return self._call(fn, method, req, ctx)
            return grpc.unary_unary_rpc_method_handler(
                _uu, request_deserializer=rd, response_serializer=rs)

        if handler.unary_stream:
            fn = handler.unary_stream
            def _us(req, ctx): return self._stream_call(fn, method, req, ctx)
            return grpc.unary_stream_rpc_method_handler(
                _us, request_deserializer=rd, response_serializer=rs)

        if handler.stream_unary:
            fn = handler.stream_unary
            def _su(req, ctx): return self._call(fn, method, req, ctx)
            return grpc.stream_unary_rpc_method_handler(
                _su, request_deserializer=rd, response_serializer=rs)

        if handler.stream_stream:
            fn = handler.stream_stream
            def _ss(req, ctx): return self._stream_call(fn, method, req, ctx)
            return grpc.stream_stream_rpc_method_handler(
                _ss, request_deserializer=rd, response_serializer=rs)

        return handler  # unrecognised shape — pass through unchanged

    def _call(self, fn, method, request, context):
        """Wrap a unary or client-streaming call with structured logging + metrics."""
        start = time.monotonic()
        req_id = extract_incoming(context).get("x-request-id", "-")
        req_id_short = req_id[:8] if len(req_id) >= 8 else req_id
        try:
            result = fn(request, context)
            elapsed = (time.monotonic() - start) * 1000
            # Emit a structured JSON log line via log/slog-equivalent.
            log.info("unary rpc", extra={
                "method": method, "status": "OK",
                "duration_ms": round(elapsed, 2), "request_id": req_id_short,
            })
            metrics.record(method, elapsed, ok=True)
            return result
        except Exception as exc:
            elapsed = (time.monotonic() - start) * 1000
            log.warning("unary rpc", extra={
                "method": method, "status": "ERROR",
                "duration_ms": round(elapsed, 2), "request_id": req_id_short,
                "error": str(exc),
            })
            metrics.record(method, elapsed, ok=False)
            raise

    def _stream_call(self, fn, method, request, context):
        """Wrap a server-streaming or bidi call with structured logging + metrics."""
        start = time.monotonic()
        req_id = extract_incoming(context).get("x-request-id", "-")[:8]
        log.debug("stream opened", extra={"method": method, "request_id": req_id})
        try:
            yield from fn(request, context)
            elapsed = (time.monotonic() - start) * 1000
            log.info("stream closed", extra={
                "method": method, "status": "OK",
                "duration_ms": round(elapsed, 0), "request_id": req_id,
            })
            metrics.record(method, elapsed, ok=True)
        except Exception as exc:
            elapsed = (time.monotonic() - start) * 1000
            log.error("stream closed", extra={
                "method": method, "status": "ERROR",
                "duration_ms": round(elapsed, 0), "request_id": req_id,
                "error": str(exc),
            })
            metrics.record(method, elapsed, ok=False)
            raise
