// health.go — gRPC health checking protocol implementation.
//
// ── What is gRPC health checking? ────────────────────────────────────────────
//
// gRPC defines a standard health-check service in:
//   google.golang.org/grpc/health/grpc_health_v1
//
// It exposes two RPCs:
//   Check(HealthCheckRequest) returns (HealthCheckResponse)  — unary, one-shot
//   Watch(HealthCheckRequest) returns (stream HealthCheckResponse) — server stream
//
// Status values:  SERVING | NOT_SERVING | SERVICE_UNKNOWN
//
// Tools like grpcurl, Kubernetes liveness probes, and Envoy use this protocol
// to determine whether a server is ready to receive traffic.
//
// Usage:
//   grpcurl -plaintext localhost:50051 grpc.health.v1.Health/Check
//
// The service name "" (empty string) is the overall server health.
// Individual services can also report independently, e.g. "chat.ChatService".
package server

import (
	"google.golang.org/grpc"
	"google.golang.org/grpc/health"
	"google.golang.org/grpc/health/grpc_health_v1"
)

// NewHealthServer creates and registers the gRPC health service.
// Returns the health server so callers can update service status at runtime.
func NewHealthServer(grpcServer *grpc.Server) *health.Server {
	h := health.NewServer()

	// "" means overall server health.
	h.SetServingStatus("", grpc_health_v1.HealthCheckResponse_SERVING)
	// Named service status — tools can query individual services.
	h.SetServingStatus("chat.ChatService", grpc_health_v1.HealthCheckResponse_SERVING)

	grpc_health_v1.RegisterHealthServer(grpcServer, h)
	return h
}
