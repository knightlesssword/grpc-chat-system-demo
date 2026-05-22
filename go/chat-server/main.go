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
	"learngrpc/chat/chat-server/auth"
	"learngrpc/chat/chat-server/client"
	"learngrpc/chat/chat-server/codec"
	"learngrpc/chat/chat-server/config"
	"learngrpc/chat/chat-server/interceptor"
	"learngrpc/chat/chat-server/server"
)

const (
	chatAddr = ":50051"
	botAddr  = "localhost:50052"
)

func main() {
	// ── 0a. Register custom logging codec (Phase 13) ─────────────────────────
	// Comment this out to silence per-message encode/decode logs.
	codec.Register()

	// ── 0b. Initialise OpenTelemetry tracer ───────────────────────────────────
	// Returns a shutdown function that flushes buffered spans on exit.
	shutdownTracer := interceptor.InitTracer("chat-server")
	defer shutdownTracer(context.Background())

	// ── 1. Connect to the Python bot service (Go as gRPC client) ─────────────
	// Try mTLS; fall back to insecure when certs are not present.
	botCreds, tlsErr := config.ClientMTLSCredentials()
	var botTransport grpc.DialOption
	if tlsErr != nil {
		log.Printf("mTLS creds unavailable (%v) — using insecure for bot client", tlsErr)
		botTransport = grpc.WithTransportCredentials(insecure.NewCredentials())
	} else {
		log.Println("→ Bot client using mTLS")
		botTransport = grpc.WithTransportCredentials(botCreds)
	}

	// Issue a JWT so the Go client can authenticate to the Python bot service.
	token, tokenErr := auth.IssueToken("go-chat-server", []string{"service"}, 24*time.Hour)
	if tokenErr != nil {
		log.Fatalf("issue JWT: %v", tokenErr)
	}

	botOpts := config.ClientOptions(append(
		interceptor.OTelClientOptions(),
		botTransport,
		grpc.WithPerRPCCredentials(auth.BearerCredentials{Token: token}),
		grpc.WithChainUnaryInterceptor(interceptor.CorrelationUnary()),
		grpc.WithChainStreamInterceptor(interceptor.CorrelationStream()),
	)...)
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

	// ── 2. Build server options: TLS + interceptor chain ─────────────────────
	// Try mTLS; fall back to insecure so demos work without certs.
	srvCreds, srvTLSErr := config.ServerMTLSCredentials()
	var tlsOpt grpc.ServerOption
	if srvTLSErr != nil {
		log.Printf("server mTLS unavailable (%v) — running insecure", srvTLSErr)
		tlsOpt = grpc.Creds(insecure.NewCredentials())
	} else {
		log.Println("→ Chat server using mTLS")
		tlsOpt = grpc.Creds(srvCreds)
	}

	// Interceptor chain (left = outermost = runs first):
	//   Auth    — rejects unauthenticated calls
	//   Metrics — records call counts + latency
	//   Logger  — emits structured JSON log line
	// OTel stats handler is added separately (it uses a lower-level hook).
	srvOpts := append(
		config.ServerOptions(),
		tlsOpt,
		grpc.ChainUnaryInterceptor(
			interceptor.AuthUnary(),
			interceptor.MetricsUnary(),
			interceptor.UnaryLogger(),
		),
		grpc.ChainStreamInterceptor(
			interceptor.AuthStream(),
			interceptor.MetricsStream(),
			interceptor.StreamLogger(),
		),
	)
	// OTel stats handler: instruments every RPC at transport level.
	srvOpts = append(srvOpts, interceptor.OTelServerOptions()...)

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
	interceptor.Metrics.Print() // dump call stats before shutdown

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

	// Issue a demo token for the client demos.
	demoToken, _ := auth.IssueToken("demo-user", []string{"member"}, time.Hour)
	chatClient, conn := client.NewChatClientWithAuth(chatAddr, demoToken)
	defer conn.Close()

	// Demo: unauthenticated call → UNAUTHENTICATED.
	unauthClient, unauthConn := client.NewChatClient(chatAddr) // no token
	defer unauthConn.Close()
	client.DemoUnauthenticated(unauthClient)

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

	// Demo 9: compression size comparison (Phase 12).
	client.DemoCompression(chatAddr)

	// Demo 10: name resolvers — DNS + static (Phase 13).
	client.DemoResolvers()

	// Demo 11: gRPC patterns — aggregation, anti-patterns, event streaming (Phase 15).
	server.DemoAntiPattern(chatClient, room.Id)
	server.DemoEventStreamingOneof(chatClient, room.Id)
}
