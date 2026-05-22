// backpressure_demo.go — makes flow control and backpressure observable.
package client

import (
	"context"
	"fmt"
	"io"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	chatpb "learngrpc/chat/gen/chat"
)

// DemoSlowConsumer demonstrates what happens when a WatchRoom subscriber reads
// messages slowly while the server sends them quickly.
//
// Observable behaviour:
//   - The hub's subscriber channel (cap 64) fills up.
//   - hub.publish() logs "dropped msg for N slow subscriber(s)".
//   - The slow client only receives the first 64 messages; the rest are dropped.
//   - The fast-sending goroutine is never blocked — it does not wait for the
//     slow subscriber.
//
// This shows backpressure isolation: one slow client cannot stall the room.
func DemoSlowConsumer(client chatpb.ChatServiceClient, roomID string) {
	fmt.Println("\n[GoClient] ── Slow consumer / backpressure demo ─────────────")

	// Goroutine A: subscribe to the room with a 50ms delay per message (slow).
	slowCtx, slowCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer slowCancel()

	slowStream, err := client.WatchRoom(slowCtx, &chatpb.WatchRoomRequest{
		RoomId:   roomID,
		ViewerId: "slow-consumer",
	})
	if err != nil {
		fmt.Printf("  WatchRoom (slow) error: %v\n", err)
		return
	}

	received := make(chan int, 1)
	go func() {
		count := 0
		for {
			_, err := slowStream.Recv()
			if err != nil {
				received <- count
				return
			}
			count++
			// Simulate slow processing — sleep before reading the next message.
			// While we sleep, the server accumulates messages in our hub channel.
			// Once the channel (cap 64) is full, new messages are dropped.
			time.Sleep(50 * time.Millisecond)
		}
	}()

	// Goroutine B: rapidly send 80 messages to the room.
	// 80 > hub channel capacity (64), so some will be dropped for the slow subscriber.
	sendCtx, sendCancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer sendCancel()

	fmt.Println("  Sending 80 messages rapidly...")
	for i := range 80 {
		_, err := client.SendMessage(sendCtx, &chatpb.SendMessageRequest{
			RoomId:   roomID,
			SenderId: "user-1",
			Content: &chatpb.MessageContent{
				Content: &chatpb.MessageContent_Text{
					Text: fmt.Sprintf("flood message %d", i),
				},
			},
		})
		if err != nil {
			fmt.Printf("  SendMessage error at %d: %v\n", i, err)
			break
		}
	}

	// Cancel the slow subscriber and report how many it actually received.
	slowCancel()
	count := <-received
	fmt.Printf("  Slow consumer received %d/80 messages (rest dropped by hub)\n", count)
}

// DemoLargeUpload streams 100 chunks and shows throughput metrics logged by the server.
//
// With 100 small chunks the HTTP/2 flow control window is unlikely to fill
// (each chunk is ~1KB vs a 1MB window), so Send() never blocks here.
// To observe blocking: raise chunk size to > window size.
func DemoLargeUpload(client chatpb.ChatServiceClient) {
	fmt.Println("\n[GoClient] ── Large upload (100 chunks) demo ───────────────")

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	stream, err := client.UploadFile(ctx)
	if err != nil {
		fmt.Printf("  UploadFile error: %v\n", err)
		return
	}

	const chunkCount = 100
	chunkData := make([]byte, 1024) // 1 KB per chunk = 100 KB total
	for i := range chunkData {
		chunkData[i] = byte(i % 256)
	}

	start := time.Now()
	for i := range chunkCount {
		err := stream.Send(&chatpb.FileChunk{
			FileId: "large-upload-demo",
			Seq:    int32(i),
			Data:   chunkData,
			IsLast: i == chunkCount-1,
		})
		if err != nil {
			fmt.Printf("  Send error at chunk %d: %v\n", i, err)
			return
		}
	}

	result, err := stream.CloseAndRecv()
	if err != nil {
		fmt.Printf("  CloseAndRecv error: %v\n", err)
		return
	}
	elapsed := time.Since(start)
	fmt.Printf("  Upload done: chunks=%d bytes=%d elapsed=%v\n",
		result.ChunksReceived, result.TotalBytes, elapsed.Round(time.Millisecond))
}

// DemoStreamCancellation demonstrates all three cancellation paths:
//   1. Client cancels the context — server sees ctx.Done().
//   2. Server deadline on the stream context expires.
//   3. Server closes the stream by returning from the handler.
func DemoStreamCancellation(client chatpb.ChatServiceClient, roomID string) {
	fmt.Println("\n[GoClient] ── Stream cancellation paths demo ────────────────")

	// Path 1: client cancels via context.
	{
		ctx, cancel := context.WithCancel(context.Background())
		stream, _ := client.WatchRoom(ctx, &chatpb.WatchRoomRequest{
			RoomId: roomID, ViewerId: "cancel-demo",
		})
		go func() {
			time.Sleep(100 * time.Millisecond)
			cancel() // sends HTTP/2 RST_STREAM to the server
		}()
		_, err := stream.Recv()
		st, _ := status.FromError(err)
		fmt.Printf("  Path 1 (client cancel): code=%s\n", st.Code())
	}

	// Path 2: context deadline expires mid-stream.
	{
		ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
		defer cancel()
		stream, _ := client.WatchRoom(ctx, &chatpb.WatchRoomRequest{
			RoomId: roomID, ViewerId: "deadline-demo",
		})
		_, err := stream.Recv()
		st, _ := status.FromError(err)
		// Could be DeadlineExceeded or Canceled depending on timing.
		fmt.Printf("  Path 2 (deadline):      code=%s\n", st.Code())
	}

	// Path 3: observe bidi stream ending when client half-closes with CloseSend.
	{
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		bidi, err := client.Chat(ctx)
		if err != nil {
			fmt.Printf("  Path 3 Chat error: %v\n", err)
			return
		}
		bidi.Send(&chatpb.ChatMessage{
			RoomId: roomID, SenderId: "user-1", Text: "last message",
			SentAt: timestamppb.Now(),
		})
		// CloseSend half-closes the client side. The server sees io.EOF on Recv()
		// and returns, which closes the server side too.
		bidi.CloseSend()
		for {
			_, err := bidi.Recv()
			if err == io.EOF || status.Code(err) == codes.OK || err != nil {
				fmt.Printf("  Path 3 (CloseSend):     stream ended (%v)\n", status.Code(err))
				return
			}
		}
	}
}
