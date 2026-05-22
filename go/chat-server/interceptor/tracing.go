// interceptor/tracing.go — OpenTelemetry distributed tracing setup.
//
// ── What is distributed tracing? ─────────────────────────────────────────────
//
// A trace represents one end-to-end request across all services.
// It is composed of spans — one span per unit of work (one RPC call, one DB
// query, one function call you care about).
//
// Each span records:
//   TraceID   — shared across all spans in one trace (correlates services)
//   SpanID    — unique to this span
//   ParentID  — the span that caused this one (builds the call tree)
//   Name      — what happened ("chat.ChatService/SendMessage")
//   Attributes — key/value metadata (method, status, user_id, …)
//   Events    — timestamped log entries within the span
//   Start/End — when the work started and finished
//
// ── OpenTelemetry in gRPC ─────────────────────────────────────────────────────
//
// go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc
// provides drop-in interceptors that:
//   - start a span for every incoming/outgoing RPC
//   - propagate the W3C traceparent header so the span tree works cross-service
//   - record gRPC attributes: rpc.system, rpc.service, rpc.method, rpc.grpc.status
//
// ── Exporter ─────────────────────────────────────────────────────────────────
//
// We use the stdout exporter (no Jaeger/Tempo needed) so you can see the span
// JSON in the terminal. In production replace with:
//   go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc  (OTLP/gRPC)
//   go.opentelemetry.io/otel/exporters/jaeger                         (Jaeger)
package interceptor

import (
	"context"
	"fmt"
	"os"

	"go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/exporters/stdout/stdouttrace"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.26.0"
	"google.golang.org/grpc"
)

// InitTracer sets up the global OTel TracerProvider with a stdout exporter.
// Returns a shutdown function — call it on server shutdown to flush spans.
func InitTracer(serviceName string) func(context.Context) error {
	// Stdout exporter: prints completed spans as JSON to os.Stdout.
	// Pretty=true adds indentation so it's readable in the terminal.
	exporter, err := stdouttrace.New(
		stdouttrace.WithWriter(os.Stdout),
		stdouttrace.WithPrettyPrint(),
	)
	if err != nil {
		fmt.Printf("[tracing] failed to create stdout exporter: %v\n", err)
		return func(context.Context) error { return nil }
	}

	// Resource describes this service to the tracing backend.
	// Attributes appear on every span from this process.
	res := resource.NewWithAttributes(
		semconv.SchemaURL,
		semconv.ServiceName(serviceName),
		semconv.ServiceVersion("dev"),
	)

	// TracerProvider manages the lifecycle of tracers and exporters.
	// WithBatcher: spans are exported asynchronously in batches.
	// WithSampler: AlwaysSample means every RPC is traced.
	//   In production use TraceIDRatioBased(0.01) to sample 1% of calls.
	tp := sdktrace.NewTracerProvider(
		sdktrace.WithBatcher(exporter),
		sdktrace.WithResource(res),
		sdktrace.WithSampler(sdktrace.AlwaysSample()),
	)

	// Register as the global provider so otelgrpc interceptors find it.
	otel.SetTracerProvider(tp)

	fmt.Printf("[tracing] OpenTelemetry tracer initialised (stdout exporter) service=%s\n", serviceName)
	return tp.Shutdown
}

// OTelServerOptions returns gRPC server options that instrument every RPC with
// an OTel span. Add these alongside your interceptors in grpc.NewServer().
//
// otelgrpc uses gRPC stats handlers (not interceptors) to instrument calls.
// Stats handlers fire on lower-level events than interceptors, so they can
// capture transport-level timing more accurately.
func OTelServerOptions() []grpc.ServerOption {
	return []grpc.ServerOption{
		grpc.StatsHandler(otelgrpc.NewServerHandler()),
	}
}

// OTelClientOptions returns gRPC dial options that instrument every outgoing
// RPC with an OTel span and propagate the traceparent header.
func OTelClientOptions() []grpc.DialOption {
	return []grpc.DialOption{
		grpc.WithStatsHandler(otelgrpc.NewClientHandler()),
	}
}
