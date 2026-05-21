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

## Proto Files (shared, top-level)

```
proto/
  chat/
    chat.proto      ← implemented by Go Chat Server
  bot/
    bot.proto       ← implemented by Python Bot Service
```

Generated code goes into:
- `go/gen/` — Go generated code (via protoc-gen-go + protoc-gen-go-grpc)
- `py/gen/` — Python generated code (via grpc_tools.protoc)

---

## Directory Structure

```
learngrpcbidi/
├── proto/
│   ├── chat/
│   │   └── chat.proto
│   └── bot/
│       └── bot.proto
├── go/
│   ├── gen/                  ← generated proto code (do not edit)
│   ├── chat-server/
│   │   ├── main.go
│   │   ├── server/           ← service handler implementations
│   │   ├── client/           ← Go's client to the Python bot
│   │   ├── interceptor/      ← unary + stream interceptors
│   │   ├── auth/             ← JWT validation
│   │   └── config/
│   ├── go.mod
│   └── Makefile
├── py/
│   ├── gen/                  ← generated proto code (do not edit)
│   ├── bot-service/
│   │   ├── server.py         ← BotService gRPC server
│   │   ├── client.py         ← Python's client to Go chat server
│   │   ├── interceptor.py    ← Python interceptors
│   │   └── auth.py
│   ├── requirements.txt
│   └── Makefile
└── README.md
```

---

## Prerequisites

### Protoc compiler

```bash
# Windows (winget)
winget install protocolbuffers.protobuf

# or download from https://github.com/protocolbuffers/protobuf/releases
# and add to PATH
protoc --version   # should print libprotoc 3.x or 4.x / 25.x+
```

### Go toolchain

```bash
go version   # 1.21+ recommended

# Install gRPC code generation plugins
go install google.golang.org/protobuf/cmd/protoc-gen-go@latest
go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@latest

# Make sure $GOPATH/bin is on your PATH
# Windows: $env:PATH += ";$env:GOPATH\bin"
```

### Python toolchain

```bash
python --version   # 3.9+ recommended

# Install gRPC and codegen tools
pip install grpcio grpcio-tools grpcio-reflection grpcio-health-checking
pip install protobuf
```

---

## Generating Code

From the repo root:

```bash
# Go
protoc \
  --proto_path=proto \
  --go_out=go/gen --go_opt=paths=source_relative \
  --go-grpc_out=go/gen --go-grpc_opt=paths=source_relative \
  chat/chat.proto bot/bot.proto

# Python
python -m grpc_tools.protoc \
  --proto_path=proto \
  --python_out=py/gen \
  --grpc_python_out=py/gen \
  chat/chat.proto bot/bot.proto
```

Makefiles in `go/` and `py/` wrap these commands.

---

## Running

```bash
# Terminal 1 — start the Python bot service first
cd py
python bot-service/server.py

# Terminal 2 — start the Go chat server
cd go
go run ./chat-server/main.go

# Terminal 3 — optional: run a Python client manually
cd py
python bot-service/client.py
```

---

## Concept Map

Every gRPC concept from the learning syllabus maps to a specific file. Once the build is complete, this table will link each topic to the exact file and line range.

| Topic area | Where to look |
|---|---|
| Proto basics (messages, types, enums) | `proto/chat/chat.proto` |
| Schema evolution, reserved fields | `proto/chat/chat.proto` comments |
| Unary RPC | `go/chat-server/server/unary.go` |
| Server streaming | `go/chat-server/server/stream_server.go` |
| Client streaming | `go/chat-server/server/stream_client.go` |
| Bidirectional streaming | `go/chat-server/server/stream_bidi.go` |
| Deadlines & cancellation | `go/chat-server/client/` |
| Retry policy | `go/chat-server/config/service_config.go` |
| Metadata (headers/trailers) | `go/chat-server/server/metadata.go` |
| Interceptors (Go) | `go/chat-server/interceptor/` |
| Interceptors (Python) | `py/bot-service/interceptor.py` |
| Error handling + status codes | `go/chat-server/server/errors.go` |
| Rich error details | `go/chat-server/server/errors.go` |
| TLS | `go/chat-server/config/tls.go` + `py/bot-service/auth.py` |
| mTLS | same files, flagged section |
| JWT auth | `go/chat-server/auth/` + `py/bot-service/auth.py` |
| Health checks | `go/chat-server/server/health.go` |
| Server reflection | `go/chat-server/main.go` |
| Structured logging | interceptor files in both services |
| OpenTelemetry tracing | `go/chat-server/interceptor/trace.go` |
| Compression | channel/server setup in both |
| Keepalive tuning | channel/server setup in both |
| grpcurl usage | `TOOLS.md` (added later) |
| Flow control / backpressure | `go/chat-server/server/stream_bidi.go` comments |
| gRPC-web / gateway | skipped per scope |
| Testing (unit + integration) | `go/chat-server/*_test.go` + `py/tests/` |
| Patterns (fanout, aggregation) | `go/chat-server/server/patterns.go` |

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
