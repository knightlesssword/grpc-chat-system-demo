// interceptor/correlation.go — correlation ID propagation (client-side).
//
// The client interceptors here run on the CALLING side (Go client → Go server,
// or Go server → Python bot). They ensure every outgoing call carries an
// x-request-id so logs across services can be correlated.
//
// If the calling context already has a request-id (set by an incoming server
// interceptor), that same ID is forwarded. If not, a new one is generated.
// This means the same ID flows through an entire call chain:
//
//   Python client  →[id=abc123]→  Go chat server  →[id=abc123]→  Python bot
//
// All three services log id=abc123, making it trivial to find the full trace
// for one user action across all logs.
package interceptor

import (
	"context"

	"github.com/google/uuid"
	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
)

// CorrelationUnary is a client-side UnaryInterceptor.
// It injects or forwards x-request-id on every outgoing unary call.
func CorrelationUnary() grpc.UnaryClientInterceptor {
	return func(
		ctx context.Context,
		method string,
		req, reply any,
		cc *grpc.ClientConn,
		invoker grpc.UnaryInvoker,
		opts ...grpc.CallOption,
	) error {
		ctx = ensureRequestID(ctx)
		return invoker(ctx, method, req, reply, cc, opts...)
	}
}

// CorrelationStream is a client-side StreamInterceptor.
// It injects or forwards x-request-id on every outgoing stream.
func CorrelationStream() grpc.StreamClientInterceptor {
	return func(
		ctx context.Context,
		desc *grpc.StreamDesc,
		cc *grpc.ClientConn,
		method string,
		streamer grpc.Streamer,
		opts ...grpc.CallOption,
	) (grpc.ClientStream, error) {
		ctx = ensureRequestID(ctx)
		return streamer(ctx, desc, cc, method, opts...)
	}
}

// ensureRequestID returns a context with x-request-id in outgoing metadata.
// If the context already has one (propagated from an incoming server call),
// it is forwarded unchanged. Otherwise a new UUID is generated.
func ensureRequestID(ctx context.Context) context.Context {
	// Check if there is already an outgoing request-id (manually set by caller).
	if md, ok := metadata.FromOutgoingContext(ctx); ok {
		if len(md.Get("x-request-id")) > 0 {
			return ctx // already present — forward as-is
		}
	}

	// Check if there is one in the incoming metadata (server processing a request).
	if md, ok := metadata.FromIncomingContext(ctx); ok {
		if vals := md.Get("x-request-id"); len(vals) > 0 {
			// Propagate the upstream ID downstream.
			return metadata.AppendToOutgoingContext(ctx, "x-request-id", vals[0])
		}
	}

	// No existing ID — generate a new one for this call chain.
	newID := uuid.NewString()
	return metadata.AppendToOutgoingContext(ctx, "x-request-id", newID)
}
