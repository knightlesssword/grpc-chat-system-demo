// stream_demo.go — demonstrates all three streaming RPC types from a Go client.
package client

import (
	"context"
	"fmt"
	"io"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/protobuf/types/known/timestamppb"

	pb     "learngrpc/chat/gen/chat"
	"learngrpc/chat/chat-server/auth"
	"learngrpc/chat/chat-server/config"
)

// NewChatClient creates a Go gRPC client with no token (for unauthenticated demos).
func NewChatClient(addr string) (pb.ChatServiceClient, *grpc.ClientConn) {
	creds, err := config.ClientMTLSCredentials()
	var transport grpc.DialOption
	if err != nil {
		transport = grpc.WithTransportCredentials(insecure.NewCredentials())
	} else {
		transport = grpc.WithTransportCredentials(creds)
	}
	opts := config.ClientOptions(transport)
	conn, connErr := grpc.NewClient(addr, opts...)
	if connErr != nil {
		panic(fmt.Sprintf("failed to dial chat server: %v", connErr))
	}
	return pb.NewChatServiceClient(conn), conn
}

// NewChatClientWithAuth creates a client that attaches a JWT on every call.
func NewChatClientWithAuth(addr, token string) (pb.ChatServiceClient, *grpc.ClientConn) {
	creds, err := config.ClientMTLSCredentials()
	var transport grpc.DialOption
	if err != nil {
		transport = grpc.WithTransportCredentials(insecure.NewCredentials())
	} else {
		transport = grpc.WithTransportCredentials(creds)
	}
	opts := config.ClientOptions(
		transport,
		grpc.WithPerRPCCredentials(auth.BearerCredentials{Token: token}),
	)
	conn, connErr := grpc.NewClient(addr, opts...)
	if connErr != nil {
		panic(fmt.Sprintf("failed to dial chat server: %v", connErr))
	}
	return pb.NewChatServiceClient(conn), conn
}

// DemoUnauthenticated shows a call without a token → UNAUTHENTICATED.
func DemoUnauthenticated(client pb.ChatServiceClient) {
	fmt.Println("\n[GoClient] ── Unauthenticated call demo ─────────────────────")
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_, err := client.GetUser(ctx, &pb.GetUserRequest{UserId: "user-1"})
	if err != nil {
		fmt.Printf("  GetUser (no token) → %v\n", err)
	}
}

// DemoServerStream calls WatchRoom and prints messages as they arrive.
// It runs until `count` messages are received or the context expires.
func DemoServerStream(client pb.ChatServiceClient, roomID string, count int) {
	fmt.Println("\n[GoClient] ── Server Streaming: WatchRoom ──────────────────")

	// context.WithTimeout creates a deadline for the entire stream lifetime.
	// If we haven't received `count` messages within 10s the stream is cancelled.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// OpenStream — this single call opens the HTTP/2 stream. No data is sent yet.
	stream, err := client.WatchRoom(ctx, &pb.WatchRoomRequest{
		RoomId:   roomID,
		ViewerId: "go-watcher",
	})
	if err != nil {
		fmt.Printf("[GoClient] WatchRoom error: %v\n", err)
		return
	}

	received := 0
	for received < count {
		// stream.Recv() blocks until the next message arrives, an error occurs,
		// or the context is cancelled.
		msg, err := stream.Recv()
		if err == io.EOF {
			fmt.Println("[GoClient] WatchRoom: stream closed by server")
			return
		}
		if err != nil {
			fmt.Printf("[GoClient] WatchRoom recv error: %v\n", err)
			return
		}
		fmt.Printf("[GoClient] WatchRoom ← msg id=%s sender=%s\n", msg.Id, msg.SenderId)
		received++
	}
	fmt.Printf("[GoClient] WatchRoom: received %d messages\n", received)
}

// DemoClientStream calls UploadFile and streams fake file chunks to the server.
func DemoClientStream(client pb.ChatServiceClient) {
	fmt.Println("\n[GoClient] ── Client Streaming: UploadFile ─────────────────")

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Open the client-streaming RPC. This returns a stream handle immediately.
	stream, err := client.UploadFile(ctx)
	if err != nil {
		fmt.Printf("[GoClient] UploadFile error: %v\n", err)
		return
	}

	fileID := "file-demo-001"
	chunks := [][]byte{
		[]byte("chunk-data-part-1"),
		[]byte("chunk-data-part-2"),
		[]byte("chunk-data-part-3"),
	}

	for i, data := range chunks {
		isLast := i == len(chunks)-1
		// stream.Send() writes one message onto the HTTP/2 stream.
		// It blocks only if the flow-control window is full.
		err := stream.Send(&pb.FileChunk{
			FileId: fileID,
			Seq:    int32(i),
			Data:   data,
			IsLast: isLast,
		})
		if err != nil {
			fmt.Printf("[GoClient] UploadFile send error: %v\n", err)
			return
		}
		fmt.Printf("[GoClient] UploadFile → sent chunk %d/%d (%d bytes)\n", i+1, len(chunks), len(data))
	}

	// CloseAndRecv signals we're done sending and waits for the server's single response.
	result, err := stream.CloseAndRecv()
	if err != nil {
		fmt.Printf("[GoClient] UploadFile CloseAndRecv error: %v\n", err)
		return
	}
	fmt.Printf("[GoClient] UploadFile ← result: file=%s chunks=%d bytes=%d\n",
		result.FileId, result.ChunksReceived, result.TotalBytes)
}

// DemoBidiStream calls Chat and exchanges messages bidirectionally.
func DemoBidiStream(client pb.ChatServiceClient, roomID string) {
	fmt.Println("\n[GoClient] ── Bidirectional Streaming: Chat ─────────────────")

	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()

	// Chat returns a stream where both sides can Send and Recv freely.
	stream, err := client.Chat(ctx)
	if err != nil {
		fmt.Printf("[GoClient] Chat error: %v\n", err)
		return
	}

	messages := []string{"Hello room!", "How is everyone?", "gRPC bidi is cool"}

	// Goroutine: receive messages the server sends back.
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			msg, err := stream.Recv()
			if err == io.EOF || err != nil {
				return
			}
			fmt.Printf("[GoClient] Chat ← received: sender=%s text=%q\n", msg.SenderId, msg.Text)
		}
	}()

	// Send messages with a short pause between each.
	for _, text := range messages {
		err := stream.Send(&pb.ChatMessage{
			RoomId:   roomID,
			SenderId: "go-chat-user",
			Text:     text,
			SentAt:   timestamppb.Now(),
		})
		if err != nil {
			fmt.Printf("[GoClient] Chat send error: %v\n", err)
			break
		}
		fmt.Printf("[GoClient] Chat → sent: %q\n", text)
		time.Sleep(300 * time.Millisecond)
	}

	// CloseSend tells the server we're done sending (half-close).
	// The server can still send back until it closes its side.
	stream.CloseSend()
	<-done // wait for the recv goroutine to finish
	fmt.Println("[GoClient] Chat: stream closed")
}
