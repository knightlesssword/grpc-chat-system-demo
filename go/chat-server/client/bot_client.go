// bot_client.go — Go acting as a gRPC CLIENT to the Python bot service.
//
// A gRPC channel (called "ClientConn" in Go) is the long-lived connection to a
// server. You create it once at startup and reuse it for every call.
// Channels are safe for concurrent use from multiple goroutines.
package client

import (
	"context"
	"fmt"
	"log"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	botpb  "learngrpc/chat/gen/bot"
	"learngrpc/chat/chat-server/config"
)

// NewBotClient dials the Python bot service and returns a usable client stub.
// addr example: "localhost:50052"
func NewBotClient(addr string) (botpb.BotServiceClient, *grpc.ClientConn) {
	// grpc.NewClient creates the channel. It does NOT block — the actual TCP
	// connection is established lazily on the first RPC call.
	//
	// credentials/insecure is used here (no TLS). Phase 9 adds TLS.
	opts := config.ClientOptions(grpc.WithTransportCredentials(insecure.NewCredentials()))
	conn, err := grpc.NewClient(addr, opts...)
	if err != nil {
		log.Fatalf("failed to create bot client: %v", err)
	}

	// NewBotServiceClient wraps the connection in a type-safe stub.
	// Calling stub methods translates Go method calls into gRPC wire frames.
	client := botpb.NewBotServiceClient(conn)
	return client, conn
}

// DemoGetBotStats shows a simple unary call from Go to the Python bot service.
func DemoGetBotStats(client botpb.BotServiceClient) {
	// context.WithTimeout sets a deadline for this specific call.
	// If the Python service doesn't respond in 3s, the call returns DEADLINE_EXCEEDED.
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel() // always cancel to release resources

	resp, err := client.GetBotStats(ctx, &botpb.BotStatsRequest{})
	if err != nil {
		fmt.Printf("[BotClient] GetBotStats error: %v\n", err)
		return
	}
	fmt.Printf("[BotClient] GetBotStats → checked=%d flagged=%d blocked=%d\n",
		resp.MessagesChecked, resp.MessagesFlagged, resp.MessagesBlocked)
}
