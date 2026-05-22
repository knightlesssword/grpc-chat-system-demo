// main.go — entry point for the Go Chat Server.
//
// This process is simultaneously:
//   - a gRPC SERVER  (ChatService on :50051)
//   - a gRPC CLIENT  (calls the Python BotService on :50052)
package main

import (
	"fmt"
	"log"
	"net"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/reflection"

	botpb  "learngrpc/chat/gen/bot"
	pb     "learngrpc/chat/gen/chat"
	"learngrpc/chat/chat-server/client"
	"learngrpc/chat/chat-server/server"
)

const (
	chatAddr = ":50051" // this server listens here
	botAddr  = "localhost:50052" // Python bot service address
)

func main() {
	// ── 1. Connect to the Python bot service (Go as gRPC client) ─────────────
	// We attempt to connect but don't fail if the bot isn't running yet.
	// The ChatServer handles a nil botClient gracefully.
	botConn, err := grpc.NewClient(botAddr,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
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
	// grpc.NewServer() creates the server. Options (interceptors, TLS, etc.)
	// are added here as variadic ServerOption values — Phase 6 adds interceptors.
	grpcServer := grpc.NewServer()

	// Register our ChatService implementation.
	chatServer := server.New(botClient)
	pb.RegisterChatServiceServer(grpcServer, chatServer)

	// Server reflection lets tools like grpcurl discover services without
	// knowing the .proto files in advance.
	reflection.Register(grpcServer)

	// ── 3. Start listening ────────────────────────────────────────────────────
	lis, err := net.Listen("tcp", chatAddr)
	if err != nil {
		log.Fatalf("failed to listen on %s: %v", chatAddr, err)
	}

	fmt.Printf("→ Chat gRPC server listening on %s\n", chatAddr)
	if err := grpcServer.Serve(lis); err != nil {
		log.Fatalf("server exited with error: %v", err)
	}
}
