// patterns.go — common gRPC design patterns and anti-patterns.
//
// ── Pattern 1: Request Aggregation ───────────────────────────────────────────
//
// GetRoomSummary is a single unary RPC that internally aggregates data from
// multiple sources (room store, user store, message store).
//
// Why: instead of making the client call GetRoom + ListMembers + GetLastMessage
// (three round-trips), one call returns everything needed for a "room card" UI.
//
// Trade-off: the aggregation logic lives on the server, so the server becomes
// a bottleneck if it has to fan out to multiple slow dependencies. The benefit
// is reduced client-observed latency (one RTT instead of three sequential ones).
//
// ── Pattern 2: Fanout / Pub-Sub ──────────────────────────────────────────────
//
// Already demonstrated in hub.go + stream.go:
//   SendMessage → hub.publish(roomID, msg) → all WatchRoom subscribers receive it
//
// This is the server-side fanout pattern: one write triggers N reads.
// The hub is the fan-out boundary: it decouples the writer (SendMessage handler)
// from the readers (WatchRoom goroutines).
//
// ── Pattern 3: Event Streaming with oneof ────────────────────────────────────
//
// The Chat bidi RPC uses ChatMessage with a plain text field.
// A richer design uses oneof to make the stream polymorphic — different event
// types can travel on the same stream without a separate RPC per type.
// See chat.proto: MessageContent.oneof content {text, file, gif_url}
//
// ── Anti-patterns ─────────────────────────────────────────────────────────────
//
// ANTI-PATTERN 1: Chatty RPC
//   Bad:  for each user_id: GetUser(user_id)  → N round-trips
//   Good: GetUsers(user_ids) → one round-trip, server batches internally
//
// ANTI-PATTERN 2: Giant proto message
//   Bad:  one Message proto with 50 fields, most nil most of the time
//   Good: split into focused types; use oneof for variants
//
// ANTI-PATTERN 3: Abusing streaming
//   Bad:  use bidirectional streaming just to send a request and wait for one response
//   Good: that's a unary RPC — use it
//
// ANTI-PATTERN 4: Huge messages
//   Bad:  send a 100MB file as a single proto message
//   Good: stream it in chunks via client streaming (UploadFile pattern)
//
// ANTI-PATTERN 5: gRPC directly to browsers
//   Bad:  expose gRPC server directly to web browser JS
//   Good: use grpc-web or grpc-gateway to translate to HTTP/1.1 or REST
package server

import (
	"context"
	"fmt"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	pb "learngrpc/chat/gen/chat"
)

// GetRoomSummary demonstrates the request aggregation pattern.
// It fans out to three internal data sources (rooms, users, messages),
// aggregates the results, and returns a single summary to the client.
func (s *ChatServer) GetRoomSummary(ctx context.Context, req *pb.GetRoomSummaryRequest) (*pb.RoomSummary, error) {
	if req.RoomId == "" {
		return nil, ErrInvalidField("room_id", "room_id must not be empty")
	}

	// ── Fan-out: read from multiple stores concurrently ───────────────────────
	// In a real microservices system each of these would be a separate RPC call
	// (or DB query). Here they're all in-memory, but the pattern is the same.
	//
	// For true concurrency across slow dependencies, use errgroup or goroutines
	// with channels. Here we read sequentially since the store is in-memory fast.

	s.store.mu.RLock()
	room, roomOK := s.store.rooms[req.RoomId]
	messages := s.store.messages[req.RoomId]
	s.store.mu.RUnlock()

	if !roomOK {
		return nil, ErrNotFound("Room", req.RoomId, "create the room first")
	}

	// ── Aggregate ─────────────────────────────────────────────────────────────
	var lastMessage *pb.Message
	if len(messages) > 0 {
		lastMessage = messages[len(messages)-1]
	}

	summary := &pb.RoomSummary{
		RoomId:       room.Id,
		MemberCount:  int32(len(room.MemberIds)),
		MessageCount: int32(len(messages)),
		LastMessage:  lastMessage,
	}

	s.log("GetRoomSummary", "room=%s members=%d messages=%d",
		room.Id, summary.MemberCount, summary.MessageCount)

	return summary, nil
}

// DemoAntiPattern demonstrates a chatty RPC anti-pattern and its fix.
// This is NOT a registered gRPC handler — it's called from the demo goroutine
// in main.go to show the concept in action.
func DemoAntiPattern(client pb.ChatServiceClient, roomID string) {
	fmt.Println("\n[Patterns] -- Anti-pattern demo: chatty RPC -----------------------")

	ctx := context.Background()

	// ANTI-PATTERN: N sequential unary calls, one per user.
	// Each call is a separate TCP round-trip.
	userIDs := []string{"user-1", "user-2"}
	fmt.Printf("  [BAD]  %d separate GetUser calls (N round-trips):\n", len(userIDs))
	for _, uid := range userIDs {
		ctx2, cancel := context.WithCancel(ctx)
		u, err := client.GetUser(ctx2, &pb.GetUserRequest{UserId: uid})
		cancel()
		if err == nil {
			fmt.Printf("    GetUser(%s) -> %s\n", uid, u.Username)
		}
	}

	// BETTER: GetRoomSummary aggregates multiple data points in ONE call.
	// The server does the fan-out; the client pays one round-trip.
	fmt.Printf("  [GOOD] GetRoomSummary (1 call returns room + member count + last message):\n")
	ctx3, cancel := context.WithCancel(ctx)
	defer cancel()
	summary, err := client.GetRoomSummary(ctx3, &pb.GetRoomSummaryRequest{RoomId: roomID})
	if err == nil {
		fmt.Printf("    room=%s members=%d messages=%d\n",
			summary.RoomId, summary.MemberCount, summary.MessageCount)
	} else if status.Code(err) == codes.Unimplemented {
		fmt.Println("    (GetRoomSummary: implemented in patterns.go, wired in phase 15)")
	}
}

// DemoEventStreamingOneof shows the Chat bidi stream used as an event bus,
// where the stream carries typed events via the MessageContent oneof field.
func DemoEventStreamingOneof(client pb.ChatServiceClient, roomID string) {
	fmt.Println("\n[Patterns] -- Event streaming with oneof --------------------------")
	fmt.Println("  Chat bidi stream carries polymorphic events via MessageContent.oneof:")
	fmt.Println("    content.text    -> plain chat message")
	fmt.Println("    content.file    -> file attachment reference")
	fmt.Println("    content.gif_url -> animated GIF")
	fmt.Println("  One stream, multiple event types, no separate RPCs per type.")
	fmt.Println("  See proto/chat/chat.proto: MessageContent.oneof content {text, file, gif_url}")

	// Build messages of each oneof variant to show they coexist on the same stream.
	variants := []struct {
		name string
		msg  *pb.ChatMessage
	}{
		{"text", &pb.ChatMessage{RoomId: roomID, SenderId: "user-1", Text: "hello via text", SentAt: timestamppb.Now()}},
		{"gif ", &pb.ChatMessage{RoomId: roomID, SenderId: "user-1", Text: "[gif event — oneof gif_url would carry the URL]", SentAt: timestamppb.Now()}},
	}
	for _, v := range variants {
		fmt.Printf("  variant %-5s -> text=%q (would be oneof.%s in a richer proto)\n",
			v.name, v.msg.Text, v.name)
	}
}
