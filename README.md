# gRPC Chat System — Learning Project

A minimal chat system built purely to learn gRPC. Two real services that call each other over gRPC. No Docker, no Kubernetes, no deployment infra — just gRPC concepts demonstrated with working code.

---

## What This Is

A chat backend split into two services:

- **Go — Chat Server** (`go/`): The main chat service. Handles rooms, users, and message routing. Implements all four gRPC call types. Also acts as a *client* that calls the Python bot service.
- **Python — Bot Service** (`py/`): A moderation and auto-reply bot. Implements its own gRPC server. Also acts as a *client* that connects back to the Go chat server to watch rooms and inject bot messages.

Both services are simultaneously a gRPC *server* and a gRPC *client*. This is intentional — it forces you to learn both sides in each language.

---

## Architecture

```
┌─────────────────────────────────┐        ┌─────────────────────────────────┐
│         Go Chat Server          │        │       Python Bot Service         │
│  (implements ChatService)       │        │  (implements BotService)         │
│                                 │        │                                  │
│  • CreateRoom     (unary)       │        │  • ModerateMessage (unary)       │
│  • SendMessage    (unary)       │◄──────►│  • GetBotStats     (unary)       │
│  • WatchRoom      (srv stream)  │        │  • StreamBotEvents (srv stream)  │
│  • UploadFile     (cli stream)  │        │                                  │
│  • Chat           (bidi stream) │        │  also acts as client:            │
│                                 │        │  • subscribes to WatchRoom       │
│  also acts as client:           │        │  • calls SendMessage to inject   │
│  • calls ModerateMessage        │        │    bot replies                   │
│  • calls GetBotStats            │        │                                  │
└─────────────────────────────────┘        └─────────────────────────────────┘
           :50051                                       :50052
```

---

## Directory Structure

```
learngrpcbidi/
├── certs/                          ← generated TLS certs (git-ignored, see Setup)
├── proto/
│   ├── chat/chat.proto             ← ChatService definition
│   └── bot/bot.proto               ← BotService definition
├── scripts/
│   └── gen_certs/main.go           ← one-shot cert generator (Go crypto/x509)
├── go/
│   ├── gen/                        ← generated proto code (do not edit)
│   ├── chat-server/
│   │   ├── main.go                 ← entry point: server + demo calls
│   │   ├── server/                 ← ChatService handler implementations
│   │   ├── client/                 ← Go client stubs + all demo functions
│   │   ├── interceptor/            ← auth, logging, metrics, tracing, correlation
│   │   ├── auth/                   ← JWT issue/validate + PerRPCCredentials
│   │   ├── codec/                  ← custom logging codec (Phase 13)
│   │   ├── resolver/               ← static name resolver (Phase 13)
│   │   └── config/                 ← keepalive, TLS, compression, service config
│   ├── go.mod
│   └── Makefile
├── py/
│   ├── gen/                        ← generated proto code (do not edit)
│   ├── bot-service/
│   │   ├── server.py               ← BotService gRPC server entry point
│   │   ├── client.py               ← Python client + all demo functions
│   │   ├── auth.py                 ← JWT helpers + TLS credential builders
│   │   ├── bot_loop.py             ← event-driven WatchRoom → moderate → reply loop
│   │   ├── config.py               ← keepalive + compression channel options
│   │   ├── interceptor.py          ← auth + logging interceptors
│   │   ├── metadata.py             ← incoming metadata helpers + trailer setter
│   │   └── observability.py        ← structured JSON logging, metrics, OTel tracer
│   ├── tests/
│   │   ├── test_bot_service.py     ← unit tests (no gRPC, direct servicer calls)
│   │   └── test_integration.py     ← integration tests (real server on port :0)
│   ├── requirements.txt
│   └── Makefile
└── TOOLS.md                        ← grpcurl / grpcui / ghz command reference
```

---

## Prerequisites

### Protoc compiler

```bash
# Windows (winget)
winget install protocolbuffers.protobuf

# or download from https://github.com/protocolbuffers/protobuf/releases
# and add the binary to PATH

protoc --version   # libprotoc 25.x or later
```

### Go toolchain

```bash
go version   # 1.21+ recommended

# Install gRPC code generation plugins
go install google.golang.org/protobuf/cmd/protoc-gen-go@latest
go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@latest

# Add GOPATH/bin to PATH so protoc can find the plugins
# Windows PowerShell:
$env:PATH += ";$(go env GOPATH)\bin"
```

### Python toolchain

```bash
python --version   # 3.9+ recommended

# Create and activate a virtual environment (do NOT install globally)
cd py
python -m venv venv

# Windows
venv\Scripts\pip install -r requirements.txt

# macOS / Linux
venv/bin/pip install -r requirements.txt
```

---

## First-Time Setup

### 1 — Generate TLS certificates

Both servers try mTLS at startup. Run this once from the repo root:

```bash
cd go
go run ../scripts/gen_certs/main.go -out ../certs
```

Output: `certs/ca.crt`, `certs/server.crt`, `certs/server.key`, `certs/client.crt`, `certs/client.key`

The servers fall back to insecure if certs are absent, so this step is optional for basic testing.

### 2 — Generate proto code

```bash
# Go  (from repo root)
protoc \
  --proto_path=proto \
  --go_out=go/gen --go_opt=paths=source_relative \
  --go-grpc_out=go/gen --go-grpc_opt=paths=source_relative \
  chat/chat.proto bot/bot.proto

# Python  (from repo root)
py/venv/Scripts/python -m grpc_tools.protoc \
  --proto_path=proto \
  --python_out=py/gen \
  --grpc_python_out=py/gen \
  chat/chat.proto bot/bot.proto
```

Or use the Makefiles:

```bash
cd go && make proto
cd py && make proto
```

---

## Running

Start the Python bot service first — the Go server calls it at startup.

```bash
# Terminal 1 — Python bot service  (port 50052)
cd py
venv\Scripts\python bot-service/server.py

# Terminal 2 — Go chat server  (port 50051)
# Runs all demos automatically after 500ms then waits for Ctrl-C
cd go
go run ./chat-server/main.go

# Terminal 3 — Python client demos  (optional)
# Pass a room ID printed by Terminal 2 to exercise streaming + metadata demos
cd py
venv\Scripts\python bot-service/client.py <room-id-from-terminal-2>

# Terminal 3 — Python bot event loop demo  (optional)
# Watches a room, moderates messages, auto-replies
cd py
venv\Scripts\python bot-service/bot_loop.py <room-id>
```

### What you see when the Go server starts

The server runs all demos in sequence automatically:

1. Calls Python `GetBotStats` (Go → Python, unary)
2. Creates a demo room and seeds messages
3. `DemoClientStream` — uploads 3 chunks, logs assembly
4. `DemoServerStream` — reads 1 message from WatchRoom backfill
5. `DemoBidiStream` — exchanges 3 messages over Chat
6. `DemoDeadline` — shows 1ms (DEADLINE_EXCEEDED) vs 3s (OK)
7. `DemoCancellation` — cancels WatchRoom mid-stream
8. `DemoMetadata` — sends x-request-id, reads trailers
9. `DemoErrorHandling` — triggers NotFound, InvalidArgument, etc.
10. `DemoLargeUpload` — 100 × 1KB chunks with throughput logging
11. `DemoSlowConsumer` — 80 rapid sends, hub drops logged server-side
12. `DemoStreamCancellation` — three cancellation paths
13. `DemoCompression` — proto binary vs gzip size comparison
14. `DemoResolvers` — DNS and static resolver
15. `DemoAntiPattern` — chatty RPC vs aggregation
16. `DemoUnauthenticated` — call without token → UNAUTHENTICATED

Press **Ctrl-C** to trigger graceful shutdown (metrics summary printed on exit).

---

## Running Tests

```bash
# Go — unit + integration tests
cd go
go test ./chat-server/server/... -v

# Python — unit tests (no server needed)
cd py
venv\Scripts\python -m unittest tests.test_bot_service -v

# Python — integration tests (starts its own server on port :0)
cd py
venv\Scripts\python -m unittest tests.test_integration -v

# Python — run all tests
cd py
venv\Scripts\python -m unittest discover tests -v
```

---

## Concept Map

Every gRPC concept from the learning syllabus maps to a specific file.

| Concept | File(s) |
|---|---|
| Proto basics — messages, enums, scalar types | `proto/chat/chat.proto` |
| oneof, map, repeated, nested messages | `proto/chat/chat.proto` — Message type |
| Well-known types (Timestamp) | `proto/chat/chat.proto` — import google/protobuf/timestamp.proto |
| Schema evolution, reserved fields | `proto/chat/chat.proto` — reserved block on Message |
| Proto imports across files | `proto/bot/bot.proto` — imports chat/chat.proto |
| Code generation (protoc plugins) | `go/Makefile`, `py/Makefile` |
| **Unary RPC** | `go/chat-server/server/unary.go` |
| **Server streaming** | `go/chat-server/server/stream.go` — WatchRoom |
| **Client streaming** | `go/chat-server/server/stream.go` — UploadFile |
| **Bidirectional streaming** | `go/chat-server/server/stream.go` — Chat |
| Stream lifecycle, send/recv patterns | `go/chat-server/client/stream_demo.go` |
| Pub/sub hub (fanout to live watchers) | `go/chat-server/server/hub.go` |
| Keepalive + message size limits (Go) | `go/chat-server/config/options.go` |
| Keepalive + message size limits (Python) | `py/bot-service/config.py` |
| HTTP/2 concepts (frames, windows, mux) | `go/chat-server/config/options.go` — top comment |
| Deadlines & timeouts | `go/chat-server/client/deadline_meta_demo.go` — DemoDeadline |
| Cancellation mid-stream | `go/chat-server/client/deadline_meta_demo.go` — DemoCancellation |
| Retry policy (service config JSON) | `go/chat-server/config/service_config.go` |
| Load balancing (round-robin) | `go/chat-server/config/service_config.go` |
| Metadata — outgoing headers | `go/chat-server/client/deadline_meta_demo.go` — DemoMetadata |
| Metadata — incoming (server reads) | `go/chat-server/server/metadata.go` |
| Trailers | `go/chat-server/server/unary.go` — SetTrailer, `client/deadline_meta_demo.go` |
| Metadata (Python client) | `py/bot-service/client.py` — demo_metadata |
| **Unary interceptors** (Go) | `go/chat-server/interceptor/logging.go` |
| **Stream interceptors** (Go) | `go/chat-server/interceptor/logging.go` |
| Auth interceptor — JWT validation | `go/chat-server/interceptor/auth.go` |
| Interceptor chain order | `go/chat-server/main.go` — srvOpts assembly |
| Interceptors (Python) | `py/bot-service/interceptor.py` |
| Graceful shutdown (Go) | `go/chat-server/main.go` — signal.NotifyContext + GracefulStop |
| Graceful shutdown (Python) | `py/bot-service/server.py` — signal.signal + server.stop |
| Health check protocol | `go/chat-server/server/health.go`, `py/bot-service/server.py` |
| Server reflection | `go/chat-server/main.go` — reflection.Register |
| **Error status codes** (all variants) | `go/chat-server/server/errors.go` |
| Rich errors with proto details | `go/chat-server/server/errors.go` — WithDetails |
| Client-side error inspection | `go/chat-server/client/error_demo.go` — inspectError |
| Error handling (Python) | `py/bot-service/client.py` — demo_error_handling |
| **Flow control & backpressure** — concepts | `go/chat-server/server/stream_backpressure.go` |
| Slow consumer / hub drop | `go/chat-server/client/backpressure_demo.go` — DemoSlowConsumer |
| Large upload throughput | `go/chat-server/client/backpressure_demo.go` — DemoLargeUpload |
| Stream cancellation paths | `go/chat-server/client/backpressure_demo.go` — DemoStreamCancellation |
| Flow control (Python) | `py/bot-service/client.py` — demo_flow_control |
| TLS credentials (Go) | `go/chat-server/config/tls.go` |
| mTLS — mutual certificate verification | `go/chat-server/config/tls.go` — ServerMTLSCredentials |
| Cert generation (crypto/x509) | `scripts/gen_certs/main.go` |
| JWT — issue + validate (Go) | `go/chat-server/auth/jwt.go` |
| PerRPCCredentials (Go client) | `go/chat-server/auth/jwt.go` — BearerCredentials |
| TLS + JWT (Python) | `py/bot-service/auth.py` |
| AuthMetadataPlugin (Python) | `py/bot-service/auth.py` — JWTPlugin |
| Structured logging — slog (Go) | `go/chat-server/interceptor/logging.go` |
| Correlation ID propagation | `go/chat-server/interceptor/correlation.go` |
| In-memory metrics (Go) | `go/chat-server/interceptor/metrics.go` |
| OpenTelemetry tracing (Go) | `go/chat-server/interceptor/tracing.go` |
| Structured logging + metrics (Python) | `py/bot-service/observability.py` |
| OpenTelemetry tracing (Python) | `py/bot-service/observability.py` — init_tracer |
| grpcurl / grpcui / ghz commands | `TOOLS.md` |
| gzip compression (Go) | `go/chat-server/config/compression.go` + `client/compression_demo.go` |
| Compression (Python) | `py/bot-service/config.py` — DEFAULT_COMPRESSION comment |
| Proto binary vs JSON size | `go/chat-server/client/compression_demo.go` — DemoCompression |
| Custom codec | `go/chat-server/codec/logging_codec.go` |
| DNS name resolver | `go/chat-server/client/resolver_demo.go` — DemoResolvers |
| Static name resolver | `go/chat-server/resolver/static_resolver.go` |
| Unit tests + bufconn | `go/chat-server/server/server_test.go` |
| Mock BotServiceClient | `go/chat-server/server/server_test.go` — mockBotClient |
| Integration tests (Go) | `go/chat-server/server/integration_test.go` |
| Contract tests | `go/chat-server/server/integration_test.go` — TestIntegration_ContractValidation |
| Unit tests (Python) | `py/tests/test_bot_service.py` |
| Integration tests (Python) | `py/tests/test_integration.py` |
| Request aggregation pattern | `go/chat-server/server/patterns.go` — GetRoomSummary |
| Anti-patterns (chatty RPC, giant message) | `go/chat-server/server/patterns.go` — DemoAntiPattern |
| Event streaming with oneof | `go/chat-server/server/patterns.go` — DemoEventStreamingOneof |
| Service-to-service event loop (Python) | `py/bot-service/bot_loop.py` |

---

## Key Commands Reference

```bash
# Regenerate certs (repo root)
cd go && go run ../scripts/gen_certs/main.go -out ../certs

# Regenerate proto code
cd go && make proto
cd py && make proto

# Run Go server (all demos auto-run at startup)
cd go && go run ./chat-server/main.go

# Run Python bot server
cd py && venv\Scripts\python bot-service/server.py

# Run Python client (streaming demos need a room-id)
cd py && venv\Scripts\python bot-service/client.py [room-id]

# Run bot event loop against a live room
cd py && venv\Scripts\python bot-service/bot_loop.py [room-id]

# Run all tests
cd go && go test ./chat-server/server/... -v
cd py && venv\Scripts\python -m unittest discover tests -v

# grpcurl health check (server must be running)
grpcurl -plaintext localhost:50051 grpc.health.v1.Health/Check
grpcurl -plaintext localhost:50052 grpc.health.v1.Health/Check

# grpcurl list all services
grpcurl -plaintext localhost:50051 list
```

---

## Scope Boundaries

Intentionally excluded (out of scope for this project):
- Docker / Kubernetes / cloud deployment
- gRPC-web / browser clients
- Service mesh (Istio, Linkerd)
- xDS / Consul / Etcd service discovery
- Production secrets management
- grpc-gateway (REST transcoding)

These are real gRPC topics but belong to infrastructure, not the protocol itself.
