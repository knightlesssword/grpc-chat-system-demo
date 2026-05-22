"""
observability.py — structured logging, in-memory metrics, and OTel tracing
for the Python bot service.

── Structured logging in Python ─────────────────────────────────────────────

Python's stdlib `logging` module emits free-form text by default.
We add a JSON formatter so log lines are machine-parseable — same goal
as switching Go from fmt.Printf to log/slog.

── In-memory metrics ────────────────────────────────────────────────────────

Same concept as Go's interceptor/metrics.go: counters + latency per method,
no external system needed.

── OpenTelemetry tracing ─────────────────────────────────────────────────────

opentelemetry-sdk + opentelemetry-instrumentation-grpc provide the same
auto-instrumentation as otelgrpc in Go. We use the stdout exporter so spans
appear in the terminal without a Jaeger instance.

Install: pip install opentelemetry-sdk opentelemetry-instrumentation-grpc

For this demo we keep OTel optional — if the package is not installed,
we fall back to a no-op tracer so the server starts without it.
"""

import json
import logging
import sys
import time
import threading
from collections import defaultdict


# ── Structured JSON logger ────────────────────────────────────────────────────

class _JSONFormatter(logging.Formatter):
    """Emit each log record as a single JSON line."""

    def format(self, record: logging.LogRecord) -> str:
        log = {
            "time":    self.formatTime(record, "%Y-%m-%dT%H:%M:%S"),
            "level":   record.levelname,
            "logger":  record.name,
            "msg":     record.getMessage(),
        }
        # Merge any extra fields added with logger.info("...", extra={...}).
        for k, v in record.__dict__.items():
            if k not in ("msg", "args", "levelname", "levelno", "name",
                         "pathname", "filename", "module", "exc_info",
                         "exc_text", "stack_info", "lineno", "funcName",
                         "created", "msecs", "relativeCreated", "thread",
                         "threadName", "processName", "process", "message",
                         "taskName") and not k.startswith("_"):
                log[k] = v
        return json.dumps(log)


def setup_logging(level: int = logging.DEBUG) -> logging.Logger:
    """Configure the root logger to emit JSON and return a named logger."""
    handler = logging.StreamHandler(sys.stdout)
    handler.setFormatter(_JSONFormatter())
    root = logging.getLogger()
    root.handlers = [handler]
    root.setLevel(level)
    return logging.getLogger("bot-service")


# Package-level logger — import and use this in other modules.
log = setup_logging()


# ── In-memory metrics ─────────────────────────────────────────────────────────

class _MethodMetrics:
    def __init__(self):
        self._lock       = threading.Lock()
        self.calls       = 0
        self.errors      = 0
        self.latency_sum = 0.0   # milliseconds
        self.latency_max = 0.0

    def record(self, duration_ms: float, ok: bool):
        with self._lock:
            self.calls += 1
            if not ok:
                self.errors += 1
            self.latency_sum += duration_ms
            if duration_ms > self.latency_max:
                self.latency_max = duration_ms


class MetricsRegistry:
    def __init__(self):
        self._lock   = threading.Lock()
        self._data: dict[str, _MethodMetrics] = defaultdict(_MethodMetrics)

    def record(self, method: str, duration_ms: float, ok: bool):
        with self._lock:
            self._data[method].record(duration_ms, ok)

    def print(self):
        with self._lock:
            print("\n-- Python bot service metrics ------------------------------")
            if not self._data:
                print("  (no calls recorded yet)")
                return
            for method, m in self._data.items():
                mean = m.latency_sum / m.calls if m.calls else 0
                print(f"  {method:<50} calls={m.calls:<5} errors={m.errors:<4} "
                      f"mean={mean:6.2f}ms max={m.latency_max:6.2f}ms")


# Package-level metrics registry.
metrics = MetricsRegistry()


# ── OpenTelemetry tracing (optional) ──────────────────────────────────────────

def init_tracer(service_name: str):
    """
    Initialise OTel with a stdout exporter if opentelemetry-sdk is installed.
    Returns (tracer, shutdown_fn).
    If OTel is not installed, returns a no-op tracer.
    """
    try:
        from opentelemetry import trace
        from opentelemetry.sdk.trace import TracerProvider
        from opentelemetry.sdk.trace.export import (
            BatchSpanProcessor, ConsoleSpanExporter,
        )
        from opentelemetry.sdk.resources import Resource, SERVICE_NAME

        provider = TracerProvider(
            resource=Resource.create({SERVICE_NAME: service_name}),
        )
        # ConsoleSpanExporter prints completed spans to stdout.
        provider.add_span_processor(BatchSpanProcessor(ConsoleSpanExporter()))
        trace.set_tracer_provider(provider)

        tracer = trace.get_tracer(service_name)
        log.info("opentelemetry tracer initialised", extra={"service": service_name})

        def shutdown():
            provider.shutdown()

        return tracer, shutdown

    except ImportError:
        log.warning("opentelemetry-sdk not installed — tracing disabled; "
                    "run: pip install opentelemetry-sdk opentelemetry-instrumentation-grpc")

        class _NoopTracer:
            def start_as_current_span(self, name, **_):
                import contextlib
                return contextlib.nullcontext()

        return _NoopTracer(), lambda: None
