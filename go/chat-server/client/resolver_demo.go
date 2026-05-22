// resolver_demo.go — demonstrates DNS and static name resolvers.
package client

import (
	"context"
	"fmt"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/resolver"

	chatpb  "learngrpc/chat/gen/chat"
	"learngrpc/chat/chat-server/auth"
	"learngrpc/chat/chat-server/config"
	staticresolver "learngrpc/chat/chat-server/resolver"
)

// DemoResolvers demonstrates the DNS and static name resolvers.
func DemoResolvers() {
	fmt.Println("\n[GoClient] -- Name resolver demo -----------------------------------")

	token, _ := auth.IssueToken("demo-user", []string{"member"}, time.Hour)

	tlsCred, tlsErr := config.ClientMTLSCredentials()
	var transportOpt grpc.DialOption
	if tlsErr != nil {
		transportOpt = grpc.WithInsecure() //nolint:staticcheck
	} else {
		transportOpt = grpc.WithTransportCredentials(tlsCred)
	}

	// ── DNS resolver ──────────────────────────────────────────────────────────
	// "dns:///localhost:50051" resolves "localhost" via DNS.
	// For a single-instance server this behaves like passthrough.
	// For a hostname with multiple A records (e.g. a Kubernetes headless service),
	// each record becomes a separate backend address for round-robin.
	{
		opts := config.ClientOptions(
			transportOpt,
			grpc.WithPerRPCCredentials(auth.BearerCredentials{Token: token}),
		)
		conn, err := grpc.NewClient("dns:///localhost:50051", opts...)
		if err != nil {
			fmt.Printf("  dns resolver dial error: %v\n", err)
		} else {
			defer conn.Close()
			c := chatpb.NewChatServiceClient(conn)
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			u, err := c.GetUser(ctx, &chatpb.GetUserRequest{UserId: "user-1"})
			cancel()
			if err != nil {
				fmt.Printf("  dns resolver GetUser error: %v\n", err)
			} else {
				fmt.Printf("  dns resolver  → user=%s (via dns:///localhost:50051)\n", u.Username)
			}
		}
	}

	// ── Static resolver ───────────────────────────────────────────────────────
	// Register the custom "static" scheme so gRPC knows how to resolve it.
	// Must be done before grpc.NewClient().
	resolver.Register(staticresolver.NewBuilder())

	// Both addresses point to the same server — in a real system they'd be
	// different instances. Round-robin distributes across them.
	target := "static:///localhost:50051,localhost:50051"
	opts := config.ClientOptions(
		transportOpt,
		grpc.WithPerRPCCredentials(auth.BearerCredentials{Token: token}),
	)
	conn, err := grpc.NewClient(target, opts...)
	if err != nil {
		fmt.Printf("  static resolver dial error: %v\n", err)
		return
	}
	defer conn.Close()

	c := chatpb.NewChatServiceClient(conn)
	fmt.Printf("  static resolver target=%s\n", target)
	for i := range 3 {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		u, err := c.GetUser(ctx, &chatpb.GetUserRequest{UserId: "user-1"})
		cancel()
		if err != nil {
			fmt.Printf("  call %d error: %v\n", i+1, err)
		} else {
			fmt.Printf("  call %d → user=%s\n", i+1, u.Username)
		}
	}
}
