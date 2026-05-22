// compression_demo.go — demonstrates gzip compression and measures size savings.
package client

import (
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"strings"
	"time"

	"google.golang.org/grpc"
	gczip "google.golang.org/grpc/encoding/gzip"
	"google.golang.org/protobuf/proto"

	chatpb "learngrpc/chat/gen/chat"
	"learngrpc/chat/chat-server/auth"
	"learngrpc/chat/chat-server/config"
)

// DemoCompression uploads a large payload twice — once without compression,
// once with — and prints the sizes so you can see the trade-off.
func DemoCompression(addr string) {
	fmt.Println("\n[GoClient] -- Compression demo -------------------------------------")

	// ── Part 1: static size comparison ───────────────────────────────────────
	// Build a representative Message to measure raw vs gzip bytes.
	msg := &chatpb.Message{
		Id:       "msg-compress-demo",
		RoomId:   "room-12345678",
		SenderId: "user-1",
		Content: &chatpb.MessageContent{
			Content: &chatpb.MessageContent_Text{
				// Longer text triggers meaningful compression savings.
				Text: strings.Repeat("Hello world this is a compression test message. ", 20),
			},
		},
		Tags: []string{"demo", "compression", "phase12", "grpc", "learning"},
	}

	rawBytes, _ := proto.Marshal(msg)
	var buf bytes.Buffer
	w := gzip.NewWriter(&buf)
	w.Write(rawBytes)
	w.Close()
	gzipBytes := buf.Bytes()

	fmt.Printf("  Proto binary size : %d bytes\n", len(rawBytes))
	fmt.Printf("  gzip(proto) size  : %d bytes  (%.0f%% of original)\n",
		len(gzipBytes), float64(len(gzipBytes))/float64(len(rawBytes))*100)
	fmt.Printf("  JSON equivalent   : ~%d bytes  (estimate: 2.4x proto)\n",
		int(float64(len(rawBytes))*2.4))

	// ── Part 2: live upload comparison ───────────────────────────────────────
	// Same 20 chunks, once with plain proto, once with gzip compression.
	token, _ := auth.IssueToken("demo-user", []string{"member"}, time.Hour)

	// Determine the transport credential option once.
	tlsCred, tlsErr := config.ClientMTLSCredentials()
	var transportOpt grpc.DialOption
	if tlsErr != nil {
		transportOpt = grpc.WithInsecure() //nolint:staticcheck
	} else {
		transportOpt = grpc.WithTransportCredentials(tlsCred)
	}

	// Plain client — no compression.
	plainOpts := config.ClientOptions(
		transportOpt,
		grpc.WithPerRPCCredentials(auth.BearerCredentials{Token: token}),
	)
	plainConn, _ := grpc.NewClient(addr, plainOpts...)
	defer plainConn.Close()
	plainClient := chatpb.NewChatServiceClient(plainConn)

	// Gzip client — grpc.UseCompressor tells gRPC to compress every message
	// using the registered "gzip" codec. The server decompresses automatically;
	// no server-side change is needed.
	gzipOpts := config.ClientOptions(
		transportOpt,
		grpc.WithPerRPCCredentials(auth.BearerCredentials{Token: token}),
		grpc.WithDefaultCallOptions(grpc.UseCompressor(gczip.Name)),
	)
	gzipConn, _ := grpc.NewClient(addr, gzipOpts...)
	defer gzipConn.Close()
	gzipClient := chatpb.NewChatServiceClient(gzipConn)

	// 4 KB per chunk — large enough to benefit from compression.
	bigChunk := []byte(strings.Repeat("ABCDEFGH", 512))

	for _, pair := range []struct {
		label  string
		client chatpb.ChatServiceClient
	}{
		{"plain", plainClient},
		{"gzip ", gzipClient},
	} {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		stream, err := pair.client.UploadFile(ctx)
		if err != nil {
			cancel()
			fmt.Printf("  [%s] UploadFile open error: %v\n", pair.label, err)
			continue
		}
		start := time.Now()
		for i := range 20 {
			stream.Send(&chatpb.FileChunk{
				FileId: "compress-demo-" + pair.label,
				Seq:    int32(i),
				Data:   bigChunk,
				IsLast: i == 19,
			})
		}
		result, err := stream.CloseAndRecv()
		elapsed := time.Since(start)
		cancel()
		if err != nil {
			fmt.Printf("  [%s] error: %v\n", pair.label, err)
			continue
		}
		fmt.Printf("  [%s] uploaded payload_bytes=%d  elapsed=%v\n",
			pair.label, result.TotalBytes, elapsed.Round(time.Millisecond))
	}
	fmt.Println("  (gzip saves wire bandwidth at the cost of CPU; for small messages it adds overhead)")
}
