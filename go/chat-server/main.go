// main.go — entry point for the Go Chat Server.
//
// This process is simultaneously:
//   - a gRPC SERVER  (ChatService on :50051)
//   - a gRPC CLIENT  (calls the Python BotService on :50052)
package main

import (
	"context"
	"fmt"
	"log"
	"net"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/reflection"

	botpb   "learngrpc/chat/gen/bot"
	chatpb  "learngrpc/chat/gen/chat"
	"learngrpc/chat/chat-server/client"
	"learngrpc/chat/chat-server/config"
	"learngrpc/chat/chat-server/server"
)

const (
	chatAddr = ":50051" // this server listens here
	botAddr  = "localhost:50052" // Python bot service address
)

func main() {
	// ── 1. Connect to the Python bot service (Go as gRPC client) ─────────────
	// ClientOptions() bundles keepalive + message-size limits.
	// insecure.NewCredentials() is appended here; Phase 9 replaces it with TLS.
	botOpts := config.ClientOptions(grpc.WithTransportCredentials(insecure.NewCredentials()))
	botConn, err := grpc.NewClient(botAddr, botOpts...)
	var botClient botpb.BotServiceClient
	if err != nil {
		log.Printf("warning: could not create bot client: %v — moderation disabled", err)
	} else {
		botClient = botpb.NewBotServiceClient(botConn)
		defer botConn.Close()
		fmt.Printf("→ Bot client ready (targeting %s)\n", botAddr)

		// Demo call to Python from Go at startup.
		client.DemoGetBotStats(botClient)
	}

	// ── 2. Create the gRPC server ─────────────────────────────────────────────
	// ServerOptions() provides keepalive + message-size limits.
	// Phase 6 will append interceptor options here.
	grpcServer := grpc.NewServer(config.ServerOptions()...)

	// Register our ChatService implementation.
	chatServer := server.New(botClient)
	chatpb.RegisterChatServiceServer(grpcServer, chatServer)

	// Server reflection lets tools like grpcurl discover services without
	// knowing the .proto files in advance.
	reflection.Register(grpcServer)

	// ── 3. Start listening ────────────────────────────────────────────────────
	lis, err := net.Listen("tcp", chatAddr)
	if err != nil {
		log.Fatalf("failed to listen on %s: %v", chatAddr, err)
	}

	fmt.Printf("→ Chat gRPC server listening on %s\n", chatAddr)

	// Run streaming demos in the background after a short delay so the server
	// is ready. In production you'd have a separate client binary.
	go runStreamingDemos()

	if err := grpcServer.Serve(lis); err != nil {
		log.Fatalf("server exited with error: %v", err)
	}
}

func runStreamingDemos() {
	time.Sleep(500 * time.Millisecond) // let the server finish starting

	chatClient, conn := client.NewChatClient(chatAddr)
	defer conn.Close()

	// Create a room to use in demos.
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	room, err := chatClient.CreateRoom(ctx, &chatpb.CreateRoomRequest{
		Name: "demo-room",
		Type: chatpb.RoomType_ROOM_TYPE_PUBLIC,
	})
	cancel()
	if err != nil {
		log.Printf("demo: could not create room: %v", err)
		return
	}

	// Demo 1: client streaming (upload).
	client.DemoClientStream(chatClient)

	// Demo 2: send a message so WatchRoom has something to receive.
	ctx2, cancel2 := context.WithTimeout(context.Background(), 3*time.Second)
	chatClient.SendMessage(ctx2, &chatpb.SendMessageRequest{
		RoomId:   room.Id,
		SenderId: "user-1",
		Content:  &chatpb.MessageContent{Content: &chatpb.MessageContent_Text{Text: "hello watcher"}},
	})
	cancel2()

	// Demo 3: server streaming (watch room — reads backfill message).
	client.DemoServerStream(chatClient, room.Id, 1)

	// Demo 4: bidirectional streaming (chat).
	client.DemoBidiStream(chatClient, room.Id)

	// Demo 5: deadlines and cancellation (Phase 5).
	client.DemoDeadline(chatClient, room.Id)
	client.DemoCancellation(chatClient, room.Id)

	// Demo 6: metadata headers and trailers (Phase 5).
	client.DemoMetadata(chatClient, room.Id)
	client.DemoOutgoingHeader(chatClient, room.Id)
}
