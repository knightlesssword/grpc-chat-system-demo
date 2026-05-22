// stream.go — all three streaming RPC implementations.
//
// gRPC has three streaming patterns beyond unary:
//
//  1. Server streaming  — client sends ONE request, server sends MANY responses.
//     Use when: live feeds, tailing logs, push notifications.
//
//  2. Client streaming  — client sends MANY requests, server sends ONE response.
//     Use when: chunked uploads, batch inserts, aggregation.
//
//  3. Bidirectional     — both sides send independently on the same stream.
//     Use when: chat, real-time collaboration, command & control.
package server

import (
	"fmt"
	"io"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	pb "learngrpc/chat/gen/chat"
)

// ── 1. Server Streaming ───────────────────────────────────────────────────────

// WatchRoom — client subscribes to live messages in a room.
//
// Generated signature: WatchRoom(*WatchRoomRequest, ChatService_WatchRoomServer) error
//
// ChatService_WatchRoomServer is an interface with:
//   - Send(*Message) error         — push one message to the client
//   - Context() context.Context    — carries deadline and cancellation
//
// The method runs in its own goroutine per connected client.
// It must block until the stream ends (client cancels, deadline, or error).
func (s *ChatServer) WatchRoom(req *pb.WatchRoomRequest, stream pb.ChatService_WatchRoomServer) error {
	if req.RoomId == "" {
		return status.Errorf(codes.InvalidArgument, "room_id is required")
	}

	// Verify the room exists.
	s.store.mu.RLock()
	_, ok := s.store.rooms[req.RoomId]
	// Also send all existing messages as backfill before live updates.
	backfill := make([]*pb.Message, len(s.store.messages[req.RoomId]))
	copy(backfill, s.store.messages[req.RoomId])
	s.store.mu.RUnlock()

	if !ok {
		return status.Errorf(codes.NotFound, "room %q not found", req.RoomId)
	}

	// Register this stream with the hub so new messages reach it.
	sub := s.hub.subscribe(req.RoomId)
	defer s.hub.unsubscribe(sub) // always clean up when the stream ends

	s.log("WatchRoom", "viewer=%s room=%s connected (backfill=%d)", req.ViewerId, req.RoomId, len(backfill))

	// Send backfill: messages that arrived before this subscriber connected.
	for _, msg := range backfill {
		if err := stream.Send(msg); err != nil {
			return err // client disconnected during backfill
		}
	}

	// Block waiting for new messages from the hub or stream cancellation.
	for {
		select {
		case msg, open := <-sub.ch:
			if !open {
				// hub.unsubscribe closed the channel — stream is ending.
				return nil
			}
			// stream.Send() writes one message to the HTTP/2 DATA frame.
			// It returns an error if the client has disconnected.
			if err := stream.Send(msg); err != nil {
				return err
			}

		case <-stream.Context().Done():
			// Client cancelled the stream or deadline exceeded.
			// stream.Context().Err() tells you which.
			s.log("WatchRoom", "viewer=%s disconnected: %v", req.ViewerId, stream.Context().Err())
			return nil
		}
	}
}

// ── 2. Client Streaming ───────────────────────────────────────────────────────

// UploadFile — client streams file chunks; server assembles and responds once.
//
// Generated signature: UploadFile(ChatService_UploadFileServer) error
//
// ChatService_UploadFileServer is an interface with:
//   - Recv() (*FileChunk, error)    — read next chunk from the client
//   - SendAndClose(*UploadResult)   — send the single response and close
//   - Context() context.Context
//
// Recv() returns (nil, io.EOF) when the client has sent all chunks and closed
// its side. That is not an error — it's the normal end-of-stream signal.
func (s *ChatServer) UploadFile(stream pb.ChatService_UploadFileServer) error {
	var (
		fileID         string
		totalBytes     int64
		chunksReceived int32
		start          = time.Now()
	)

	for {
		// stream.Recv() blocks until:
		//   a) the next chunk arrives from the client
		//   b) the client calls CloseSend() → returns io.EOF
		//   c) the context is cancelled / deadline exceeded → returns error
		//   d) the HTTP/2 connection drops → returns error
		//
		// There is no explicit flow-control call here — HTTP/2 handles it.
		// If the server stops calling Recv(), the client's Send() will
		// eventually block when the server's receive window is full.
		chunk, err := stream.Recv()
		if err == io.EOF {
			elapsed := time.Since(start)
			throughput := float64(totalBytes) / elapsed.Seconds() / 1024
			s.log("UploadFile", "file=%s done: chunks=%d bytes=%d elapsed=%v throughput=%.1f KB/s",
				fileID, chunksReceived, totalBytes, elapsed.Round(time.Millisecond), throughput)

			return stream.SendAndClose(&pb.UploadResult{
				FileId:         fileID,
				TotalBytes:     totalBytes,
				ChunksReceived: chunksReceived,
			})
		}
		if err != nil {
			return status.Errorf(codes.Internal, "recv error: %v", err)
		}

		if fileID == "" {
			fileID = chunk.FileId
		}

		totalBytes += int64(len(chunk.Data))
		chunksReceived++

		// Log every 10th chunk to show progress without flooding the console.
		if chunksReceived%10 == 0 || chunk.IsLast {
			s.log("UploadFile", "file=%s chunk=%d bytes_so_far=%d", fileID, chunksReceived, totalBytes)
		}
	}
}

// ── 3. Bidirectional Streaming ────────────────────────────────────────────────

// Chat — full-duplex: both client and server send independently.
//
// Generated signature: Chat(ChatService_ChatServer) error
//
// ChatService_ChatServer is an interface with:
//   - Send(*ChatMessage) error      — server → client
//   - Recv() (*ChatMessage, error)  — client → server
//   - Context() context.Context
//
// Pattern used here: one goroutine reads from the client; the main goroutine
// reads from the hub and writes to the client. Both share the stream object
// which is safe for concurrent Send/Recv.
func (s *ChatServer) Chat(stream pb.ChatService_ChatServer) error {
	// We need to know the room before we can subscribe to the hub.
	// Read the first message to get the room ID, then subscribe.
	first, err := stream.Recv()
	if err != nil {
		return status.Errorf(codes.InvalidArgument, "expected first message: %v", err)
	}

	roomID := first.RoomId
	senderID := first.SenderId

	s.store.mu.RLock()
	_, roomExists := s.store.rooms[roomID]
	s.store.mu.RUnlock()
	if !roomExists {
		return status.Errorf(codes.NotFound, "room %q not found", roomID)
	}

	// Subscribe to the hub so we receive messages from other participants.
	sub := s.hub.subscribe(roomID)
	defer s.hub.unsubscribe(sub)

	s.log("Chat", "sender=%s joined room=%s", senderID, roomID)

	// Process the first message we already read.
	s.publishChatMessage(first)

	// recvErr carries errors from the reader goroutine back to the main goroutine.
	recvErr := make(chan error, 1)

	// Goroutine: continuously read messages the client sends and publish them.
	go func() {
		for {
			msg, err := stream.Recv()
			if err != nil {
				recvErr <- err // io.EOF = client closed their sending side
				return
			}
			s.publishChatMessage(msg)
		}
	}()

	// Main goroutine: read from hub (messages from ALL participants in the room)
	// and forward them to this client.
	for {
		select {
		case incomingMsg, open := <-sub.ch:
			if !open {
				return nil
			}
			// Convert the stored Message to the ChatMessage wire type.
			outbound := &pb.ChatMessage{
				RoomId:   incomingMsg.RoomId,
				SenderId: incomingMsg.SenderId,
				SentAt:   incomingMsg.SentAt,
			}
			if incomingMsg.Content != nil {
				if txt := incomingMsg.Content.GetText(); txt != "" {
					outbound.Text = txt
				}
			}
			if err := stream.Send(outbound); err != nil {
				return err
			}

		case err := <-recvErr:
			if err == io.EOF {
				s.log("Chat", "sender=%s closed send side", senderID)
				return nil
			}
			return err

		case <-stream.Context().Done():
			s.log("Chat", "sender=%s context done: %v", senderID, stream.Context().Err())
			return nil
		}
	}
}

// publishChatMessage converts a ChatMessage to a Message and stores + fans it out.
func (s *ChatServer) publishChatMessage(cm *pb.ChatMessage) {
	msg := &pb.Message{
		Id:       fmt.Sprintf("msg-%d", timestamppb.Now().AsTime().UnixNano()),
		RoomId:   cm.RoomId,
		SenderId: cm.SenderId,
		Content:  &pb.MessageContent{Content: &pb.MessageContent_Text{Text: cm.Text}},
		Status:   pb.MessageStatus_MESSAGE_STATUS_SENT,
		SentAt:   cm.SentAt,
	}
	if msg.SentAt == nil {
		msg.SentAt = timestamppb.Now()
	}

	s.store.mu.Lock()
	s.store.messages[cm.RoomId] = append(s.store.messages[cm.RoomId], msg)
	s.store.mu.Unlock()

	s.hub.publish(cm.RoomId, msg)
}

// fanout is called by SendMessage (unary) to push a stored message to live watchers.
func (s *ChatServer) fanout(roomID string, msg *pb.Message) {
	s.hub.publish(roomID, msg)
}
