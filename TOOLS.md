# gRPC Ecosystem Tools

All commands assume both servers are running:
  Terminal 1: cd go  && go run ./chat-server/main.go
  Terminal 2: cd py  && venv/Scripts/python bot-service/server.py

---

## grpcurl

Command-line tool for calling gRPC services — like curl for gRPC.
Uses server reflection so you never need the .proto files.

### Install
  # Windows (winget)
  winget install fullstorydev.grpcurl

  # or download binary from https://github.com/fullstorydev/grpcurl/releases

### List all services
  grpcurl -plaintext localhost:50051 list
  grpcurl -plaintext localhost:50052 list

### Describe a service
  grpcurl -plaintext localhost:50051 describe chat.ChatService

### Describe a specific message type
  grpcurl -plaintext localhost:50051 describe chat.Room

### Unary call — CreateRoom
  grpcurl -plaintext -d '{"name":"test-room","type":"ROOM_TYPE_PUBLIC"}' \
    localhost:50051 chat.ChatService/CreateRoom

### Unary call — GetUser
  grpcurl -plaintext -d '{"user_id":"user-1"}' \
    localhost:50051 chat.ChatService/GetUser

### Unary call with metadata (JWT)
  TOKEN=$(go run ./scripts/gen_certs/ 2>/dev/null)   # or paste a token
  grpcurl -plaintext \
    -H "authorization: Bearer <your-token>" \
    -d '{"user_id":"user-1"}' \
    localhost:50051 chat.ChatService/GetUser

### Server streaming — WatchRoom (streams until Ctrl-C)
  grpcurl -plaintext -d '{"room_id":"<room-id>","viewer_id":"grpcurl"}' \
    localhost:50051 chat.ChatService/WatchRoom

### Health check
  grpcurl -plaintext localhost:50051 grpc.health.v1.Health/Check
  grpcurl -plaintext localhost:50052 grpc.health.v1.Health/Check

  # Check a specific service
  grpcurl -plaintext -d '{"service":"chat.ChatService"}' \
    localhost:50051 grpc.health.v1.Health/Check

### With TLS (after Phase 9)
  grpcurl \
    -cacert certs/ca.crt \
    -cert certs/client.crt \
    -key  certs/client.key \
    -d '{"user_id":"user-1"}' \
    localhost:50051 chat.ChatService/GetUser

---

## grpcui

Browser-based UI for calling gRPC services interactively.

### Install
  go install github.com/fullstorydev/grpcui/cmd/grpcui@latest

### Open UI against Chat server
  grpcui -plaintext localhost:50051

  # Opens http://localhost:PORT in your browser automatically.
  # You can fill in request fields, set metadata, and send calls via the UI.

### Open UI against Bot server
  grpcui -plaintext localhost:50052

---

## Health checking

### Standard gRPC health protocol (both servers)
  grpcurl -plaintext localhost:50051 grpc.health.v1.Health/Check
  grpcurl -plaintext localhost:50052 grpc.health.v1.Health/Check

### Watch health (server streaming)
  grpcurl -plaintext -d '{"service":"chat.ChatService"}' \
    localhost:50051 grpc.health.v1.Health/Watch

---

## ghz — gRPC load testing

### Install
  # Windows: download from https://github.com/bojand/ghz/releases
  # or: go install github.com/bojand/ghz/cmd/ghz@latest

### Basic load test — SendMessage (requires a valid room_id and JWT)
  ghz --insecure \
    --call chat.ChatService.SendMessage \
    --data '{"room_id":"<room-id>","sender_id":"user-1","content":{"text":"load test"}}' \
    --total 1000 \
    --concurrency 10 \
    localhost:50051

### With JWT
  ghz --insecure \
    --call chat.ChatService.GetUser \
    --data '{"user_id":"user-1"}' \
    --metadata '{"authorization":"Bearer <token>"}' \
    --total 500 \
    localhost:50051

### With output format
  ghz --insecure \
    --call chat.ChatService.GetUser \
    --data '{"user_id":"user-1"}' \
    --format summary \
    localhost:50051

---

## Wire inspection

### Wireshark / tcpdump (plaintext only — TLS traffic is encrypted)
  # Capture on loopback
  tcpdump -i lo -w capture.pcap port 50051

  # In Wireshark: filter "grpc" or "http2" to see frames.
  # With TLS you need the private key loaded in Wireshark SSL settings.

### Read server reflection programmatically
  # The reflection API is how grpcurl discovers services.
  # In Go: import google.golang.org/grpc/reflection/grpc_reflection_v1alpha
  # and call ServerReflectionInfo() to list services + get descriptors.
