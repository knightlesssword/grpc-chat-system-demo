// unary.go — implements all four unary RPCs for ChatService.
//
// Unary RPC: client sends one request, server returns one response.
// This is the simplest gRPC call type — closest to a normal HTTP POST.
// The generated interface method signature is always:
//
//	MethodName(context.Context, *RequestType) (*ResponseType, error)
package server

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	botpb  "learngrpc/chat/gen/bot"
	pb     "learngrpc/chat/gen/chat"
)

// CreateRoom creates a new chat room and stores it in memory.
func (s *ChatServer) CreateRoom(ctx context.Context, req *pb.CreateRoomRequest) (*pb.Room, error) {
	if req.Name == "" {
		// status.Errorf returns an error with a gRPC status code.
		// The client receives this code intact — no generic "500 Internal Error".
		return nil, status.Errorf(codes.InvalidArgument, "room name is required")
	}

	room := &pb.Room{
		Id:        "room-" + uuid.NewString()[:8],
		Name:      req.Name,
		Type:      req.Type,
		Config:    req.Config,
		CreatedAt: timestamppb.Now(), // well-known Timestamp wrapper
	}

	s.store.mu.Lock()
	s.store.rooms[room.Id] = room
	s.store.mu.Unlock()

	s.log("CreateRoom", "id=%s name=%s", room.Id, room.Name)
	return room, nil
}

// GetRoom retrieves a room by ID.
func (s *ChatServer) GetRoom(ctx context.Context, req *pb.GetRoomRequest) (*pb.Room, error) {
	if req.RoomId == "" {
		return nil, status.Errorf(codes.InvalidArgument, "room_id is required")
	}

	s.store.mu.RLock()
	room, ok := s.store.rooms[req.RoomId]
	s.store.mu.RUnlock()

	if !ok {
		// NotFound is the canonical code when the resource doesn't exist.
		return nil, status.Errorf(codes.NotFound, "room %q not found", req.RoomId)
	}
	return room, nil
}

// SendMessage appends a message to the room's message list.
// If moderation is enabled on the room, it calls the Python bot service first.
func (s *ChatServer) SendMessage(ctx context.Context, req *pb.SendMessageRequest) (*pb.SendMessageResponse, error) {
	// Read metadata the client attached to this call.
	requestID, roomIDMeta := ExtractIncomingMeta(ctx)
	if requestID != "" {
		s.log("SendMessage", "x-request-id=%s x-room-id=%s", requestID, roomIDMeta)
	}

	if req.RoomId == "" || req.SenderId == "" {
		return nil, status.Errorf(codes.InvalidArgument, "room_id and sender_id are required")
	}

	s.store.mu.RLock()
	room, ok := s.store.rooms[req.RoomId]
	s.store.mu.RUnlock()
	if !ok {
		return nil, status.Errorf(codes.NotFound, "room %q not found", req.RoomId)
	}

	msg := &pb.Message{
		Id:       "msg-" + uuid.NewString()[:8],
		RoomId:   req.RoomId,
		SenderId: req.SenderId,
		Content:  req.Content,
		Status:   pb.MessageStatus_MESSAGE_STATUS_SENT,
		SentAt:   timestamppb.Now(),
	}

	// If the room has moderation enabled, call the Python bot service before
	// storing the message. This is Go acting as a gRPC CLIENT to Python.
	if room.Config != nil && room.Config.ModerationOn && s.botClient != nil {
		result, err := s.botClient.ModerateMessage(ctx, &botpb.ModerateRequest{Message: msg})
		if err != nil {
			// Bot is unavailable — log and continue rather than failing the send.
			s.log("SendMessage", "bot moderation unavailable: %v", err)
		} else if result.Verdict == botpb.Verdict_VERDICT_BLOCKED {
			return nil, status.Errorf(codes.PermissionDenied,
				"message blocked by moderation: %s", result.Reason)
		} else {
			s.log("SendMessage", "moderation verdict=%s for msg=%s", result.Verdict, msg.Id)
		}
	}

	// Store and fan out to WatchRoom subscribers.
	s.store.mu.Lock()
	s.store.messages[req.RoomId] = append(s.store.messages[req.RoomId], msg)
	s.store.mu.Unlock()

	s.fanout(req.RoomId, msg) // notify active WatchRoom streams (added in Phase 3)

	// Attach a trailer so the client can read it after the call returns.
	// Trailers are the right place for values that are only known after
	// processing (e.g. server-side processing time, cache hit/miss).
	SetTrailer(ctx, "x-message-id", msg.Id, "x-moderated", "false")

	return &pb.SendMessageResponse{
		MessageId: msg.Id,
		Status:    pb.MessageStatus_MESSAGE_STATUS_SENT,
	}, nil
}

// GetUser retrieves a user by ID.
func (s *ChatServer) GetUser(ctx context.Context, req *pb.GetUserRequest) (*pb.User, error) {
	if req.UserId == "" {
		return nil, status.Errorf(codes.InvalidArgument, "user_id is required")
	}

	s.store.mu.RLock()
	user, ok := s.store.users[req.UserId]
	s.store.mu.RUnlock()

	if !ok {
		return nil, status.Errorf(codes.NotFound, "user %q not found", req.UserId)
	}
	return user, nil
}

// GetRoomSummary is a stub for Phase 15 (aggregation pattern).
func (s *ChatServer) GetRoomSummary(ctx context.Context, req *pb.GetRoomSummaryRequest) (*pb.RoomSummary, error) {
	return nil, status.Errorf(codes.Unimplemented, "GetRoomSummary not yet implemented")
}

func (s *ChatServer) log(method, format string, args ...any) {
	fmt.Printf("[ChatServer] %s: %s\n", method, fmt.Sprintf(format, args...))
}
