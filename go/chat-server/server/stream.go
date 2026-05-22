// stream.go — stub implementations of all three streaming RPCs.
// Full implementations come in Phase 3; these stubs let the server compile now.
package server

import (
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "learngrpc/chat/gen/chat"
)

// WatchRoom — server streaming. Full implementation in Phase 3.
func (s *ChatServer) WatchRoom(req *pb.WatchRoomRequest, stream pb.ChatService_WatchRoomServer) error {
	return status.Errorf(codes.Unimplemented, "WatchRoom implemented in Phase 3")
}

// UploadFile — client streaming. Full implementation in Phase 3.
func (s *ChatServer) UploadFile(stream pb.ChatService_UploadFileServer) error {
	return status.Errorf(codes.Unimplemented, "UploadFile implemented in Phase 3")
}

// Chat — bidirectional streaming. Full implementation in Phase 3.
func (s *ChatServer) Chat(stream pb.ChatService_ChatServer) error {
	return status.Errorf(codes.Unimplemented, "Chat implemented in Phase 3")
}

// fanout sends a message to all active WatchRoom subscribers for a room.
// Populated in Phase 3 when the pub/sub hub is built.
func (s *ChatServer) fanout(roomID string, msg *pb.Message) {
	// Phase 3: hub.publish(roomID, msg)
}
