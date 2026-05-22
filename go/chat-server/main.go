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
	"os"
	"os/signal"
	"syscall"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/reflection"

	botpb   "learngrpc/chat/gen/bot"
	chatpb  "learngrpc/chat/gen/chat"
	"learngrpc/chat/chat-server/client"
	"learngrpc/chat/chat-server/config"
	"learngrpc/chat/chat-server/interceptor"
	"learngrpc/chat/chat-server/server"
)

const (
	chatAddr = ":50051"
	botAddr  = "localhost:50052"
)

func main() {
	// ── 1. Connect to the Python bot service (Go as gRPC client) ─────────────
	botOpts := config.ClientOptions(grpc.WithTransportCredentials(insecure.NewCredentials()))
	botConn, err := grpc.NewClient(botAddr, botOpts...)
	var botClient botpb.BotServiceClient
	if err != nil {
		log.Printf("warning: could not create bot client: %v — moderation disabled", err)
	} else {
		botClient = botpb.NewBotServiceClient(botConn)
		defer botConn.Close()
		fmt.Printf("→ Bot client ready (targeting %s)\n", botAddr)
		client.DemoGetBotStats(botClient)
	}

	// ── 2. Build server options: base config + interceptor chain ──────────────
	//
	// Interceptors are added as ServerOptions alongside keepalive and size limits.
	// ChainUnaryInterceptor / ChainStreamInterceptor accept multiple interceptors
	// and compose them left-to-right: first listed = outermost = runs first.
	//
	// Chain order here: UnaryLogger wraps every unary call.
	// Phase 9 will prepend an auth interceptor so auth runs before logging.
	srvOpts := append(
		config.ServerOptions(),
		grpc.ChainUnaryInterceptor(
			interceptor.UnaryLogger(),
		),
		grpc.ChainStreamInterceptor(
			interceptor.StreamLogger(),
		),
	)

	grpcServer := grpc.NewServer(srvOpts...)

	// ── 3. Register services ──────────────────────────────────────────────────
	chatServer := server.New(botClient)
	chatpb.RegisterChatServiceServer(grpcServer, chatServer)

	// Health checking — lets grpcurl / k8s probes / Envoy check server status.
	healthSrv := server.NewHealthServer(grpcServer)
	_ = healthSrv // use healthSrv.SetServingStatus() to flip status at runtime

	// Reflection — lets grpcurl list and call services without .proto files.
	// Already registered in Phase 2; kept here for visibility.
	reflection.Register(grpcServer)

	// ── 4. Start listening ────────────────────────────────────────────────────
	lis, err := net.Listen("tcp", chatAddr)
	if err != nil {
		log.Fatalf("failed to listen on %s: %v", chatAddr, err)
	}
	fmt.Printf("→ Chat gRPC server listening on %s\n", chatAddr)

	// ── 5. Graceful shutdown ──────────────────────────────────────────────────
	//
	// signal.NotifyContext cancels the returned context when SIGINT or SIGTERM
	// arrives (Ctrl-C or `kill <pid>`).
	//
	// GracefulStop() stops accepting new RPCs immediately and waits for all
	// in-flight RPCs to complete before returning. If you need a hard deadline
	// on the drain period, call Stop() after a timeout (see the goroutine below).
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go func() {
		if err := grpcServer.Serve(lis); err != nil {
			log.Printf("server stopped: %v", err)
		}
	}()

	// Run demo calls in the background once the server is ready.
	go runDemos()

	// Block until signal arrives.
	<-ctx.Done()
	fmt.Println("\n→ Shutdown signal received — draining in-flight RPCs...")

	// Mark service as NOT_SERVING so load balancers stop routing new traffic
	// before we actually stop.
	healthSrv.SetServingStatus("chat.ChatService", 0) // 0 = NOT_SERVING

	// Give in-flight RPCs up to 10 seconds to finish, then force-stop.
	drainCtx, drainCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer drainCancel()

	stopped := make(chan struct{})
	go func() {
		grpcServer.GracefulStop()
		close(stopped)
	}()

	select {
	case <-stopped:
		fmt.Println("→ Server shut down cleanly")
	case <-drainCtx.Done():
		fmt.Println("→ Drain timeout — forcing stop")
		grpcServer.Stop()
	}
}

func runDemos() {
	time.Sleep(500 * time.Millisecond)

	chatClient, conn := client.NewChatClient(chatAddr)
	defer conn.Close()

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

	client.DemoClientStream(chatClient)

	ctx2, cancel2 := context.WithTimeout(context.Background(), 3*time.Second)
	chatClient.SendMessage(ctx2, &chatpb.SendMessageRequest{
		RoomId:   room.Id,
		SenderId: "user-1",
		Content:  &chatpb.MessageContent{Content: &chatpb.MessageContent_Text{Text: "hello watcher"}},
	})
	cancel2()

	client.DemoServerStream(chatClient, room.Id, 1)
	client.DemoBidiStream(chatClient, room.Id)
	client.DemoDeadline(chatClient, room.Id)
	client.DemoCancellation(chatClient, room.Id)
	client.DemoMetadata(chatClient, room.Id)
	client.DemoOutgoingHeader(chatClient, room.Id)

	// Demo 7: error handling — status codes + rich details (Phase 7).
	client.DemoErrorHandling(chatClient)

	// Demo 8: flow control and backpressure (Phase 8).
	client.DemoLargeUpload(chatClient)
	client.DemoSlowConsumer(chatClient, room.Id)
	client.DemoStreamCancellation(chatClient, room.Id)
}
