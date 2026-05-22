// server.go — wires together the ChatServer struct.
// The struct embeds the generated UnimplementedChatServiceServer so that any
// RPC we haven't implemented yet returns codes.Unimplemented automatically
// rather than a compile error.
package server

import (
	botpb "learngrpc/chat/gen/bot"
	pb    "learngrpc/chat/gen/chat"
)

// ChatServer holds all shared state and satisfies pb.ChatServiceServer.
type ChatServer struct {
	pb.UnimplementedChatServiceServer // forward-compatibility: new RPCs won't break builds

	store     *store
	hub       *hub                    // pub/sub for WatchRoom and Chat streams
	botClient botpb.BotServiceClient  // Go as a gRPC client to the Python bot service
}

// New creates a ChatServer. botClient may be nil if the bot service is not running.
func New(botClient botpb.BotServiceClient) *ChatServer {
	return &ChatServer{
		store:     newStore(),
		hub:       newHub(),
		botClient: botClient,
	}
}
