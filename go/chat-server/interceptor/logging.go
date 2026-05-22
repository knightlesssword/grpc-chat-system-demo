// interceptor/logging.go — unary and stream server interceptors.
//
// ── What is a gRPC interceptor? ───────────────────────────────────────────────
//
// An interceptor is middleware for gRPC handlers. It wraps every RPC call
// so you can run logic before and/or after the handler executes — without
// touching the handler code itself.
//
// There are two shapes:
//
//   UnaryServerInterceptor  — wraps each unary RPC (one call → one response).
//     Signature: func(ctx, req, info, handler) (resp, error)
//     Call handler(ctx, req) to invoke the actual handler.
//     Anything before that call runs pre-handler; anything after runs post-handler.
//
//   StreamServerInterceptor — wraps each streaming RPC (any of the 3 types).
//     Signature: func(srv, stream, info, handler) error
//     Call handler(srv, stream) to invoke the actual handler.
//     The handler blocks for the lifetime of the stream.
//
// Interceptors are chained with:
//   grpc.ChainUnaryInterceptor(i1, i2, i3)   — i1 outermost, i3 innermost
//   grpc.ChainStreamInterceptor(i1, i2, i3)
//
// Chain order matters: i1 runs first on the way in, last on the way out.
// This is the same as HTTP middleware chains (think Chi, Gin, Express).
package interceptor

import (
	"context"
	"fmt"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

// UnaryLogger returns a UnaryServerInterceptor that logs every unary RPC:
// method name, status code, duration, and the request-id from metadata if present.
func UnaryLogger() grpc.UnaryServerInterceptor {
	return func(
		ctx context.Context,
		req any,
		info *grpc.UnaryServerInfo,
		handler grpc.UnaryHandler,
	) (any, error) {
		start := time.Now()

		// Read x-request-id from incoming metadata for correlation.
		reqID := requestID(ctx)

		// Call the actual handler.
		resp, err := handler(ctx, req)

		code := codes.OK
		if err != nil {
			code = status.Code(err)
		}

		fmt.Printf("[interceptor] unary  %-45s %s  %v  req=%s\n",
			info.FullMethod, code, time.Since(start).Round(time.Microsecond), reqID)

		return resp, err
	}
}

// StreamLogger returns a StreamServerInterceptor that logs stream open/close
// and the final error (if any) for every streaming RPC.
func StreamLogger() grpc.StreamServerInterceptor {
	return func(
		srv any,
		ss grpc.ServerStream,
		info *grpc.StreamServerInfo,
		handler grpc.StreamHandler,
	) error {
		start := time.Now()
		reqID := requestID(ss.Context())

		// Info fields tell you which streaming shape this is:
		//   IsClientStream — client sends multiple messages
		//   IsServerStream — server sends multiple messages
		// Bidi streaming has both true.
		fmt.Printf("[interceptor] stream  open   %-38s client=%v server=%v req=%s\n",
			info.FullMethod, info.IsClientStream, info.IsServerStream, reqID)

		// handler blocks for the lifetime of the stream.
		err := handler(srv, ss)

		code := codes.OK
		if err != nil {
			code = status.Code(err)
		}

		fmt.Printf("[interceptor] stream  close  %-38s %s  %v  req=%s\n",
			info.FullMethod, code, time.Since(start).Round(time.Millisecond), reqID)

		return err
	}
}

// requestID extracts x-request-id from incoming metadata, or returns "-".
func requestID(ctx context.Context) string {
	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		return "-"
	}
	if vals := md.Get("x-request-id"); len(vals) > 0 {
		return vals[0][:8] // first 8 chars is enough to correlate
	}
	return "-"
}
