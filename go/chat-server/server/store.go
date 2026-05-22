package server

import (
	"sync"

	pb "learngrpc/chat/gen/chat"
)

// store is a simple in-memory data store shared across all handlers.
// A sync.RWMutex lets multiple readers proceed concurrently; writers get exclusive access.
type store struct {
	mu       sync.RWMutex
	rooms    map[string]*pb.Room
	users    map[string]*pb.User
	messages map[string][]*pb.Message // room_id → ordered list of messages
}

func newStore() *store {
	s := &store{
		rooms:    make(map[string]*pb.Room),
		users:    make(map[string]*pb.User),
		messages: make(map[string][]*pb.Message),
	}
	// Seed one user so clients don't need to create one before testing.
	s.users["user-1"] = &pb.User{Id: "user-1", Username: "alice", DisplayName: "Alice", IsOnline: true}
	s.users["user-2"] = &pb.User{Id: "user-2", Username: "bob", DisplayName: "Bob", IsOnline: true}
	return s
}
