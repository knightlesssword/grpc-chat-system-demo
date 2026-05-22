// error_demo.go — demonstrates inspecting gRPC errors and rich error details.
package client

import (
	"context"
	"fmt"
	"time"

	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	chatpb "learngrpc/chat/gen/chat"
)

// DemoErrorHandling triggers several error conditions and shows how to inspect
// them structurally on the client side.
//
// The key pattern:
//   st, ok := status.FromError(err)   // always do this, not a type assertion
//   st.Code()    → codes.Code         // compare with codes.NotFound etc.
//   st.Message() → string             // human-readable, for logging
//   st.Details() → []any              // rich proto payloads, type-switch each
func DemoErrorHandling(client chatpb.ChatServiceClient) {
	fmt.Println("\n[GoClient] ── Error handling demo ───────────────────────────")

	ctx := func() context.Context {
		c, _ := context.WithTimeout(context.Background(), 3*time.Second)
		return c
	}

	// ── INVALID_ARGUMENT with BadRequest detail ───────────────────────────────
	_, err := client.CreateRoom(ctx(), &chatpb.CreateRoomRequest{Name: ""})
	inspectError("CreateRoom (empty name)", err)

	// ── NOT_FOUND with ResourceInfo detail ────────────────────────────────────
	_, err = client.GetRoom(ctx(), &chatpb.GetRoomRequest{RoomId: "does-not-exist"})
	inspectError("GetRoom (bad id)", err)

	// ── NOT_FOUND on user ─────────────────────────────────────────────────────
	_, err = client.GetUser(ctx(), &chatpb.GetUserRequest{UserId: "ghost"})
	inspectError("GetUser (unknown user)", err)

	// ── INVALID_ARGUMENT on SendMessage (missing sender) ──────────────────────
	_, err = client.SendMessage(ctx(), &chatpb.SendMessageRequest{
		RoomId:   "room-x",
		SenderId: "", // intentionally blank
	})
	inspectError("SendMessage (no sender_id)", err)

	// ── DEADLINE_EXCEEDED ─────────────────────────────────────────────────────
	tinyCtx, cancel := context.WithTimeout(context.Background(), 1*time.Millisecond)
	defer cancel()
	_, err = client.GetUser(tinyCtx, &chatpb.GetUserRequest{UserId: "user-1"})
	inspectError("GetUser (1ms deadline)", err)
}

// inspectError prints a structured view of any gRPC error.
// This is the canonical way to handle gRPC errors in Go — never type-assert
// the error directly; always go through status.FromError().
func inspectError(label string, err error) {
	if err == nil {
		fmt.Printf("  %-35s → OK\n", label)
		return
	}

	// status.FromError returns (Status, true) for gRPC errors,
	// or (Unknown status wrapping the error, false) for non-gRPC errors.
	st, ok := status.FromError(err)
	if !ok {
		fmt.Printf("  %-35s → non-gRPC error: %v\n", label, err)
		return
	}

	fmt.Printf("  %-35s → code=%-20s msg=%q\n", label, st.Code(), st.Message())

	// st.Details() unpacks the Any-encoded detail messages.
	// Each element is a proto.Message; type-switch to handle each kind.
	for _, detail := range st.Details() {
		switch d := detail.(type) {

		case *errdetails.BadRequest:
			// INVALID_ARGUMENT — lists which fields failed and why.
			for _, v := range d.FieldViolations {
				fmt.Printf("    BadRequest.FieldViolation  field=%q  desc=%q\n", v.Field, v.Description)
			}

		case *errdetails.ResourceInfo:
			// NOT_FOUND — names the missing resource.
			fmt.Printf("    ResourceInfo  type=%q  name=%q  desc=%q\n",
				d.ResourceType, d.ResourceName, d.Description)

		case *errdetails.ErrorInfo:
			// PERMISSION_DENIED / custom errors — machine-readable reason.
			fmt.Printf("    ErrorInfo  reason=%q  domain=%q  meta=%v\n",
				d.Reason, d.Domain, d.Metadata)

		case *errdetails.RequestInfo:
			// INTERNAL — echoes back the request ID for support tracing.
			fmt.Printf("    RequestInfo  request_id=%q\n", d.RequestId)

		case *errdetails.RetryInfo:
			// UNAVAILABLE — tells the client when to retry.
			fmt.Printf("    RetryInfo  retry_delay=%v\n", d.RetryDelay)

		default:
			fmt.Printf("    unknown detail type: %T\n", d)
		}
	}

	// Convenience: check specific codes without unwrapping.
	switch st.Code() {
	case codes.NotFound:
		fmt.Printf("    → client action: check the ID before retrying\n")
	case codes.InvalidArgument:
		fmt.Printf("    → client action: fix the request fields shown above\n")
	case codes.DeadlineExceeded:
		fmt.Printf("    → client action: increase timeout or reduce payload\n")
	case codes.Unavailable:
		fmt.Printf("    → client action: retry with backoff (server is temporarily down)\n")
	}
}
