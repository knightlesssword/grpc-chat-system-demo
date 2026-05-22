// interceptor/auth.go — JWT authentication interceptors.
//
// These interceptors sit in the chain BEFORE the logging interceptor so that
// unauthenticated calls are rejected before any handler logic runs.
//
// Chain order in main.go:
//   AuthUnary → LoggingUnary → handler
//
// If AuthUnary returns UNAUTHENTICATED, LoggingUnary still logs the rejection
// (because it wraps the whole chain), but the handler is never called.
package interceptor

import (
	"context"
	"strings"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"learngrpc/chat/chat-server/auth"
)

// unauthenticatedMethods lists RPC full-methods that bypass JWT auth.
// Health checks and reflection must be reachable without a token.
var unauthenticatedMethods = map[string]bool{
	"/grpc.health.v1.Health/Check":               true,
	"/grpc.health.v1.Health/Watch":               true,
	"/grpc.reflection.v1alpha.ServerReflection/ServerReflectionInfo": true,
}

// AuthUnary returns a UnaryServerInterceptor that validates JWT tokens.
func AuthUnary() grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
		if unauthenticatedMethods[info.FullMethod] {
			return handler(ctx, req) // skip auth for exempt methods
		}
		ctx, err := validateToken(ctx)
		if err != nil {
			return nil, err
		}
		return handler(ctx, req)
	}
}

// AuthStream returns a StreamServerInterceptor that validates JWT tokens.
func AuthStream() grpc.StreamServerInterceptor {
	return func(srv any, ss grpc.ServerStream, info *grpc.StreamServerInfo, handler grpc.StreamHandler) error {
		if unauthenticatedMethods[info.FullMethod] {
			return handler(srv, ss)
		}
		if _, err := validateToken(ss.Context()); err != nil {
			return err
		}
		return handler(srv, ss)
	}
}

// validateToken extracts and validates the Bearer token from incoming metadata.
// Returns an enriched context (could carry claims) or UNAUTHENTICATED.
func validateToken(ctx context.Context) (context.Context, error) {
	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		return ctx, status.Error(codes.Unauthenticated, "missing metadata")
	}

	vals := md.Get("authorization")
	if len(vals) == 0 {
		return ctx, status.Error(codes.Unauthenticated, "missing authorization header")
	}

	// Expected format: "Bearer <token>"
	parts := strings.SplitN(vals[0], " ", 2)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "bearer") {
		return ctx, status.Error(codes.Unauthenticated, "authorization header must be 'Bearer <token>'")
	}

	claims, err := auth.ValidateToken(parts[1])
	if err != nil {
		// Map JWT errors to UNAUTHENTICATED, not INTERNAL.
		// Never return raw JWT error messages to callers — they may leak info.
		return ctx, status.Errorf(codes.Unauthenticated, "invalid token")
	}

	// Store claims in context so handlers can access user identity.
	// Use a private key type to avoid collisions with other context values.
	ctx = context.WithValue(ctx, claimsKey{}, claims)
	return ctx, nil
}

type claimsKey struct{}

// ClaimsFromContext retrieves JWT claims stored by the auth interceptor.
// Returns nil if the context was not processed by AuthUnary/AuthStream
// (e.g. health check paths that bypass auth).
func ClaimsFromContext(ctx context.Context) *auth.Claims {
	c, _ := ctx.Value(claimsKey{}).(*auth.Claims)
	return c
}
