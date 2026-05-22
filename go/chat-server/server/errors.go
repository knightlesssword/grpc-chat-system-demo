// errors.go — gRPC error construction helpers and rich error payloads.
//
// ── gRPC status model ─────────────────────────────────────────────────────────
//
// Every gRPC call completes with a Status, which has:
//   Code    — one of ~17 canonical codes (codes.OK, codes.NotFound, …)
//   Message — a human-readable string (for logs, NOT for end-user display)
//   Details — optional list of proto messages that carry structured context
//
// The status travels in the HTTP/2 trailers:
//   grpc-status  : integer code
//   grpc-message : percent-encoded message string
//   grpc-status-details-bin : base64(proto-encoded Status with details)
//
// On the client side:
//   status.FromError(err)           → *status.Status, bool
//   st.Code()                       → codes.Code
//   st.Message()                    → string
//   st.Details()                    → []any (each is a proto.Message)
//
// ── When to use which code ────────────────────────────────────────────────────
//
//   OK                — success (not an error, but part of the model)
//   INVALID_ARGUMENT  — caller sent bad input (field missing, wrong format)
//                       Use with BadRequest details to name the bad field.
//   NOT_FOUND         — resource doesn't exist
//                       Use with ResourceInfo details to name the resource.
//   ALREADY_EXISTS    — create failed because the resource already exists
//   PERMISSION_DENIED — caller is authenticated but not authorised
//                       Use with ErrorInfo to explain the missing permission.
//   UNAUTHENTICATED   — caller has no/invalid credentials
//   RESOURCE_EXHAUSTED— rate limit hit, quota exceeded
//   FAILED_PRECONDITION — operation rejected because system is in wrong state
//   INTERNAL          — unexpected server bug; don't leak details to the client
//   UNAVAILABLE       — server temporarily down; safe to retry (use UNAVAILABLE
//                       NOT INTERNAL when a dependency is unreachable)
//   DEADLINE_EXCEEDED — operation ran out of time (may have partially completed)
//   UNIMPLEMENTED     — method not implemented / not supported by this server
//
// ── Rich errors (error details) ───────────────────────────────────────────────
//
// google.golang.org/genproto/googleapis/rpc/errdetails provides standard
// proto messages you attach to a Status via st.WithDetails(...):
//
//   BadRequest        — lists field violations (field name + description)
//   ResourceInfo      — names the missing/conflicting resource
//   ErrorInfo         — structured error reason + domain + metadata map
//   RetryInfo         — tells the client how long to wait before retrying
//   RequestInfo       — echoes back the request ID for support traceability
//   LocalizedMessage  — human-readable message in the caller's locale
//
// Rule: use rich details for errors clients need to ACT on programmatically.
// A plain string message is fine for errors that are only ever logged.
package server

import (
	"time"

	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/durationpb"
)

// ErrInvalidField returns INVALID_ARGUMENT with a BadRequest detail that names
// the exact field that failed validation.
// Client can extract the field name programmatically to highlight it in a UI.
func ErrInvalidField(field, description string) error {
	st := status.New(codes.InvalidArgument, "request validation failed")
	st, _ = st.WithDetails(&errdetails.BadRequest{
		FieldViolations: []*errdetails.BadRequest_FieldViolation{
			{Field: field, Description: description},
		},
	})
	return st.Err()
}

// ErrNotFound returns NOT_FOUND with a ResourceInfo detail naming the resource.
func ErrNotFound(resourceType, resourceName, description string) error {
	st := status.New(codes.NotFound, resourceType+" not found")
	st, _ = st.WithDetails(&errdetails.ResourceInfo{
		ResourceType: resourceType,
		ResourceName: resourceName,
		Description:  description,
	})
	return st.Err()
}

// ErrPermissionDenied returns PERMISSION_DENIED with an ErrorInfo detail that
// carries a machine-readable reason and domain.
func ErrPermissionDenied(reason, domain string, meta map[string]string) error {
	st := status.New(codes.PermissionDenied, "permission denied: "+reason)
	st, _ = st.WithDetails(&errdetails.ErrorInfo{
		Reason:   reason,
		Domain:   domain,
		Metadata: meta,
	})
	return st.Err()
}

// ErrUnavailable wraps a dependency failure as UNAVAILABLE with a RetryInfo
// hint. UNAVAILABLE (not INTERNAL) is the right code when a downstream service
// is temporarily unreachable — it signals to the client that retrying is safe.
func ErrUnavailable(msg string, retryAfter time.Duration) error {
	st := status.New(codes.Unavailable, msg)
	if retryAfter > 0 {
		// RetryInfo.RetryDelay is a protobuf Duration — tells the client how
		// long to wait before the next attempt. The retry policy in service
		// config (Phase 5) handles automatic retries; this detail is for
		// callers that implement their own retry loop.
		st, _ = st.WithDetails(&errdetails.RetryInfo{
			RetryDelay: durationpb.New(retryAfter),
		})
	}
	return st.Err()
}

// ErrInternal wraps an unexpected server error as INTERNAL.
// Never include raw error details in the message — they may leak sensitive info.
// Log the full error server-side; return a generic message to the client.
func ErrInternal(requestID string) error {
	st := status.New(codes.Internal, "an internal error occurred")
	st, _ = st.WithDetails(&errdetails.RequestInfo{
		RequestId: requestID,
		ServingData: "check server logs for request-id=" + requestID,
	})
	return st.Err()
}
