// deadline_meta_demo.go — deadlines, cancellation, metadata, and trailer demos.
package client

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"

	chatpb "learngrpc/chat/gen/chat"
)

// DemoDeadline shows context.WithTimeout enforcing a per-call deadline.
//
// Every gRPC call should have a deadline. Without one, a hung server holds
// the client goroutine forever. The deadline travels to the server inside
// the HTTP/2 grpc-timeout header so the server can honour it too.
func DemoDeadline(client chatpb.ChatServiceClient, roomID string) {
	fmt.Println("\n[GoClient] ── Deadline demo ─────────────────────────────────")

	// 1ms deadline — guaranteed to expire before any real network work.
	ctx, cancel := context.WithTimeout(context.Background(), 1*time.Millisecond)
	defer cancel()

	_, err := client.GetRoom(ctx, &chatpb.GetRoomRequest{RoomId: roomID})
	if err != nil {
		// The error code will be DEADLINE_EXCEEDED.
		// grpc/status package lets you inspect it structurally.
		fmt.Printf("  GetRoom (1ms deadline) → %v\n", err)
	}

	// Normal deadline — plenty of time.
	ctx2, cancel2 := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel2()
	room, err := client.GetRoom(ctx2, &chatpb.GetRoomRequest{RoomId: roomID})
	if err != nil {
		fmt.Printf("  GetRoom (3s deadline) error: %v\n", err)
	} else {
		fmt.Printf("  GetRoom (3s deadline) → %s\n", room.Name)
	}
}

// DemoCancellation shows cancelling a server-streaming call mid-flight.
//
// Calling cancel() on the context sends an HTTP/2 RST_STREAM frame to the
// server. The server's stream.Context().Done() channel closes, letting the
// handler exit cleanly rather than continuing to send into a dead stream.
func DemoCancellation(client chatpb.ChatServiceClient, roomID string) {
	fmt.Println("\n[GoClient] ── Cancellation demo ─────────────────────────────")

	ctx, cancel := context.WithCancel(context.Background())

	stream, err := client.WatchRoom(ctx, &chatpb.WatchRoomRequest{
		RoomId:   roomID,
		ViewerId: "cancellation-demo",
	})
	if err != nil {
		fmt.Printf("  WatchRoom error: %v\n", err)
		return
	}

	// Cancel after 200ms — stream is still open at this point.
	go func() {
		time.Sleep(200 * time.Millisecond)
		fmt.Println("  cancelling stream context...")
		cancel()
	}()

	// Recv will return a non-nil error once the context is cancelled.
	for {
		_, err := stream.Recv()
		if err != nil {
			fmt.Printf("  WatchRoom ended: %v\n", err)
			return
		}
	}
}

// DemoMetadata shows attaching outgoing metadata (headers) and reading
// trailers returned by the server.
//
// Metadata flow:
//   client → server : metadata.NewOutgoingContext(ctx, md)
//   server reads it : metadata.FromIncomingContext(ctx)
//   server → client : grpc.SetTrailer(ctx, md)
//   client reads it : var t metadata.MD; grpc.Trailer(&t) — after call returns
func DemoMetadata(client chatpb.ChatServiceClient, roomID string) {
	fmt.Println("\n[GoClient] ── Metadata demo ──────────────────────────────────")

	// Build outgoing metadata.
	// metadata.Pairs(k, v, k, v, ...) creates a metadata.MD map.
	// Keys are always lowercased; values are string slices (multiple values allowed).
	outMD := metadata.Pairs(
		"x-request-id", uuid.NewString(),
		"x-room-id", roomID,
	)

	// Attach the metadata to the context.
	// All calls made with this context will carry the metadata.
	ctx := metadata.NewOutgoingContext(
		context.Background(),
		outMD,
	)
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	// Declare a variable to receive trailers; pass it as a CallOption.
	// grpc.Trailer(&trailer) is populated after the RPC returns.
	var trailer metadata.MD

	resp, err := client.SendMessage(
		ctx,
		&chatpb.SendMessageRequest{
			RoomId:   roomID,
			SenderId: "user-1",
			Content:  &chatpb.MessageContent{Content: &chatpb.MessageContent_Text{Text: "metadata demo"}},
		},
		grpc.Trailer(&trailer), // register trailer receiver
	)
	if err != nil {
		fmt.Printf("  SendMessage error: %v\n", err)
		return
	}

	fmt.Printf("  SendMessage → message_id=%s\n", resp.MessageId)

	// Read trailers the server set via grpc.SetTrailer(ctx, ...).
	// trailer is now populated.
	for k, vals := range trailer {
		fmt.Printf("  trailer %s = %v\n", k, vals)
	}
}

// DemoOutgoingHeader shows reading the response *header* (not trailer).
// Headers arrive before the first message; trailers arrive at stream end.
func DemoOutgoingHeader(client chatpb.ChatServiceClient, roomID string) {
	fmt.Println("\n[GoClient] ── Response header demo ──────────────────────────")

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	// grpc.Header(&header) collects the initial response headers.
	var header metadata.MD
	_, err := client.GetRoom(ctx,
		&chatpb.GetRoomRequest{RoomId: roomID},
		grpc.Header(&header),
	)
	if err != nil {
		fmt.Printf("  GetRoom error: %v\n", err)
		return
	}
	fmt.Printf("  Response header keys: %v\n", func() []string {
		keys := make([]string, 0, len(header))
		for k := range header {
			keys = append(keys, k)
		}
		return keys
	}())
}
