// server_test.go — unit tests using bufconn (in-process gRPC, no real port).
//
// ── bufconn: in-process gRPC testing ─────────────────────────────────────────
//
// bufconn.Listen creates an in-memory connection. The gRPC server and client
// both use it — no TCP socket, no port number, no network.
//
// Advantages:
//   - Tests run without port conflicts
//   - No cleanup of OS resources needed
//   - Much faster than real network round-trips
//   - Works in parallel test runs without flakiness
//
// The pattern:
//   lis := bufconn.Listen(bufSize)           // in-memory listener
//   grpcServer.Serve(lis)                    // server uses it
//   conn, _ := grpc.NewClient("passthrough:///test",
//       grpc.WithContextDialer(func(ctx, _) (net.Conn, error) {
//           return lis.DialContext(ctx)       // client uses it
//       }),
//   )
//
// ── Mock: BotServiceClient ────────────────────────────────────────────────────
//
// The ChatServer calls the Python bot via botpb.BotServiceClient.
// In unit tests we don't want to run Python, so we inject a hand-written mock.
// The mock implements the same interface and returns controlled values.
//
// In production codebases, use mockgen (github.com/uber-go/mock) to auto-generate
// mocks from interfaces. Here we hand-write for clarity.
package server_test

import (
	"context"
	"net"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"

	botpb  "learngrpc/chat/gen/bot"
	chatpb "learngrpc/chat/gen/chat"
	"learngrpc/chat/chat-server/server"
)

const bufSize = 1 << 20 // 1 MB in-memory buffer

// ── Mock BotServiceClient ─────────────────────────────────────────────────────

type mockBotClient struct {
	// ModerateVerdict controls what ModerateMessage returns.
	ModerateVerdict botpb.Verdict
}

func (m *mockBotClient) ModerateMessage(_ context.Context, req *botpb.ModerateRequest, _ ...grpc.CallOption) (*botpb.ModerationResult, error) {
	return &botpb.ModerationResult{
		MessageId: req.Message.Id,
		Verdict:   m.ModerateVerdict,
		Reason:    "mock",
	}, nil
}

func (m *mockBotClient) GetBotStats(_ context.Context, _ *botpb.BotStatsRequest, _ ...grpc.CallOption) (*botpb.BotStatsResponse, error) {
	return &botpb.BotStatsResponse{MessagesChecked: 42}, nil
}

func (m *mockBotClient) StreamBotEvents(_ context.Context, _ *botpb.BotEventRequest, _ ...grpc.CallOption) (botpb.BotService_StreamBotEventsClient, error) {
	return nil, status.Error(codes.Unimplemented, "not used in unit tests")
}

// ── Test harness ──────────────────────────────────────────────────────────────

// newTestServer starts a ChatServer with bufconn and returns a connected client.
// The returned cancel func stops the server and closes the connection.
func newTestServer(t *testing.T, bot botpb.BotServiceClient) (chatpb.ChatServiceClient, func()) {
	t.Helper()

	lis := bufconn.Listen(bufSize)

	// No interceptors in unit tests — we're testing handler logic, not middleware.
	grpcSrv := grpc.NewServer()
	chatSrv := server.New(bot)
	chatpb.RegisterChatServiceServer(grpcSrv, chatSrv)

	go grpcSrv.Serve(lis)

	conn, err := grpc.NewClient(
		"passthrough:///bufconn",
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return lis.DialContext(ctx)
		}),
	)
	if err != nil {
		t.Fatalf("bufconn dial: %v", err)
	}

	client := chatpb.NewChatServiceClient(conn)
	cancel := func() {
		conn.Close()
		grpcSrv.Stop()
		lis.Close()
	}
	return client, cancel
}

func ctx(t *testing.T) context.Context {
	t.Helper()
	c, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	t.Cleanup(cancel)
	return c
}

// ── Tests ─────────────────────────────────────────────────────────────────────

func TestCreateRoom_OK(t *testing.T) {
	client, stop := newTestServer(t, nil)
	defer stop()

	room, err := client.CreateRoom(ctx(t), &chatpb.CreateRoomRequest{
		Name: "test-room",
		Type: chatpb.RoomType_ROOM_TYPE_PUBLIC,
	})
	if err != nil {
		t.Fatalf("CreateRoom: %v", err)
	}
	if room.Name != "test-room" {
		t.Errorf("got name=%q, want %q", room.Name, "test-room")
	}
	if room.Id == "" {
		t.Error("expected non-empty room ID")
	}
}

func TestCreateRoom_EmptyName(t *testing.T) {
	client, stop := newTestServer(t, nil)
	defer stop()

	_, err := client.CreateRoom(ctx(t), &chatpb.CreateRoomRequest{Name: ""})
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if code := status.Code(err); code != codes.InvalidArgument {
		t.Errorf("got code=%v, want INVALID_ARGUMENT", code)
	}
}

func TestGetRoom_NotFound(t *testing.T) {
	client, stop := newTestServer(t, nil)
	defer stop()

	_, err := client.GetRoom(ctx(t), &chatpb.GetRoomRequest{RoomId: "does-not-exist"})
	if status.Code(err) != codes.NotFound {
		t.Errorf("got %v, want NOT_FOUND", status.Code(err))
	}
}

func TestGetUser_SeededUsers(t *testing.T) {
	client, stop := newTestServer(t, nil)
	defer stop()

	// The store is seeded with user-1 and user-2 in newStore().
	u, err := client.GetUser(ctx(t), &chatpb.GetUserRequest{UserId: "user-1"})
	if err != nil {
		t.Fatalf("GetUser: %v", err)
	}
	if u.Username != "alice" {
		t.Errorf("got username=%q, want %q", u.Username, "alice")
	}
}

func TestSendMessage_ModerationBlocked(t *testing.T) {
	// The mock bot returns VERDICT_BLOCKED — SendMessage should fail with PermissionDenied.
	mockBot := &mockBotClient{ModerateVerdict: botpb.Verdict_VERDICT_BLOCKED}
	client, stop := newTestServer(t, mockBot)
	defer stop()

	// Create a room with moderation ON.
	room, err := client.CreateRoom(ctx(t), &chatpb.CreateRoomRequest{
		Name: "mod-room",
		Type: chatpb.RoomType_ROOM_TYPE_PUBLIC,
		Config: &chatpb.RoomConfig{
			ModerationOn: true,
			AllowBots:    true,
		},
	})
	if err != nil {
		t.Fatalf("CreateRoom: %v", err)
	}

	_, err = client.SendMessage(ctx(t), &chatpb.SendMessageRequest{
		RoomId:   room.Id,
		SenderId: "user-1",
		Content:  &chatpb.MessageContent{Content: &chatpb.MessageContent_Text{Text: "spam"}},
	})
	if status.Code(err) != codes.PermissionDenied {
		t.Errorf("got %v, want PERMISSION_DENIED", status.Code(err))
	}
}

func TestSendMessage_ModerationClean(t *testing.T) {
	mockBot := &mockBotClient{ModerateVerdict: botpb.Verdict_VERDICT_CLEAN}
	client, stop := newTestServer(t, mockBot)
	defer stop()

	room, _ := client.CreateRoom(ctx(t), &chatpb.CreateRoomRequest{
		Name: "clean-room",
		Config: &chatpb.RoomConfig{ModerationOn: true},
	})

	resp, err := client.SendMessage(ctx(t), &chatpb.SendMessageRequest{
		RoomId:   room.Id,
		SenderId: "user-1",
		Content:  &chatpb.MessageContent{Content: &chatpb.MessageContent_Text{Text: "hello"}},
	})
	if err != nil {
		t.Fatalf("SendMessage: %v", err)
	}
	if resp.MessageId == "" {
		t.Error("expected non-empty message ID")
	}
}

func TestRoundTrip_CreateGetRoom(t *testing.T) {
	client, stop := newTestServer(t, nil)
	defer stop()

	created, _ := client.CreateRoom(ctx(t), &chatpb.CreateRoomRequest{
		Name: "round-trip-room",
		Type: chatpb.RoomType_ROOM_TYPE_PRIVATE,
	})

	fetched, err := client.GetRoom(ctx(t), &chatpb.GetRoomRequest{RoomId: created.Id})
	if err != nil {
		t.Fatalf("GetRoom: %v", err)
	}
	if fetched.Name != created.Name {
		t.Errorf("name mismatch: created=%q fetched=%q", created.Name, fetched.Name)
	}
	if fetched.Type != chatpb.RoomType_ROOM_TYPE_PRIVATE {
		t.Errorf("type mismatch: got %v", fetched.Type)
	}
}
