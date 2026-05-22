// interceptor/logging.go — structured logging interceptors using log/slog.
//
// ── Why structured logging? ───────────────────────────────────────────────────
//
// fmt.Printf produces free-form text. log/slog produces machine-parseable
// key=value pairs (text handler) or JSON (JSON handler).
//
// Structured logs are:
//   - Queryable: "show me all calls where method=SendMessage AND status=NOT_FOUND"
//   - Consistent: every log line has the same fields in the same positions
//   - Aggregatable: latency dashboards, error-rate charts, per-method breakdowns
//
// log/slog (stdlib since Go 1.21) writes to any io.Writer via a Handler:
//   slog.NewTextHandler(os.Stderr, opts) → key=value
//   slog.NewJSONHandler(os.Stderr, opts) → {"time":...,"level":...,"msg":...}
//
// ── Correlation IDs ───────────────────────────────────────────────────────────
//
// A correlation ID (request ID) is a random string generated once per request
// by the originating client. It is forwarded in metadata on every downstream
// call so you can stitch together logs across multiple services.
//
// Flow:
//   1. Client interceptor: if no x-request-id in ctx, generate a UUID and add it.
//   2. Client sends it as metadata on the outgoing call.
//   3. Server interceptor: reads x-request-id from incoming metadata.
//   4. Server logs every line with request_id=<id>.
//   5. Server propagates the same ID on any outgoing calls it makes.
//
// In production you'd also propagate via OpenTelemetry trace context (W3C
// traceparent header) which carries both a trace ID and span ID.
package interceptor

import (
	"context"
	"log/slog"
	"os"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

// logger is the package-level structured logger.
// JSON handler makes logs machine-parseable by log aggregation tools.
var logger = slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
	Level: slog.LevelDebug,
}))

// UnaryLogger returns a UnaryServerInterceptor that emits a structured log
// line for every unary RPC with: method, status, duration_ms, request_id.
func UnaryLogger() grpc.UnaryServerInterceptor {
	return func(
		ctx context.Context,
		req any,
		info *grpc.UnaryServerInfo,
		handler grpc.UnaryHandler,
	) (any, error) {
		start := time.Now()
		reqID := requestID(ctx)

		resp, err := handler(ctx, req)

		code := codes.OK
		if err != nil {
			code = status.Code(err)
		}

		// slog.With() attaches key-value pairs to every log record.
		// These become JSON fields — greppable, filterable, dashboardable.
		logger.LogAttrs(ctx, logLevel(code), "unary rpc",
			slog.String("method", info.FullMethod),
			slog.String("status", code.String()),
			slog.Float64("duration_ms", float64(time.Since(start).Microseconds())/1000),
			slog.String("request_id", reqID),
		)

		return resp, err
	}
}

// StreamLogger returns a StreamServerInterceptor that logs stream open/close.
func StreamLogger() grpc.StreamServerInterceptor {
	return func(
		srv any,
		ss grpc.ServerStream,
		info *grpc.StreamServerInfo,
		handler grpc.StreamHandler,
	) error {
		start := time.Now()
		reqID := requestID(ss.Context())

		logger.LogAttrs(ss.Context(), slog.LevelDebug, "stream opened",
			slog.String("method", info.FullMethod),
			slog.Bool("client_stream", info.IsClientStream),
			slog.Bool("server_stream", info.IsServerStream),
			slog.String("request_id", reqID),
		)

		err := handler(srv, ss)

		code := codes.OK
		if err != nil {
			code = status.Code(err)
		}

		logger.LogAttrs(ss.Context(), logLevel(code), "stream closed",
			slog.String("method", info.FullMethod),
			slog.String("status", code.String()),
			slog.Float64("duration_ms", float64(time.Since(start).Milliseconds())),
			slog.String("request_id", reqID),
		)

		return err
	}
}

// logLevel maps gRPC codes to slog levels so errors stand out in log viewers.
func logLevel(code codes.Code) slog.Level {
	switch code {
	case codes.OK:
		return slog.LevelInfo
	case codes.NotFound, codes.AlreadyExists, codes.InvalidArgument,
		codes.FailedPrecondition, codes.Unauthenticated, codes.PermissionDenied:
		return slog.LevelWarn
	default:
		return slog.LevelError
	}
}

// requestID extracts x-request-id from incoming metadata, returns "-" if absent.
func requestID(ctx context.Context) string {
	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		return "-"
	}
	if vals := md.Get("x-request-id"); len(vals) > 0 {
		if len(vals[0]) >= 8 {
			return vals[0][:8]
		}
		return vals[0]
	}
	return "-"
}
