# TODO — gRPC Chat System

Work is split into phases. Each phase is runnable on its own before moving to the next.
Complete phases in order — later phases build on earlier ones.

Legend: `[Go]` = work in `go/`, `[Py]` = work in `py/`, `[Proto]` = work in `proto/`

---

## Phase 0 — Project Scaffold & Toolchain

- [ ] Verify `protoc` is installed and on PATH
- [ ] Verify `protoc-gen-go` and `protoc-gen-go-grpc` are installed and on PATH
- [ ] Verify `grpcio`, `grpcio-tools`, `grpcio-reflection`, `grpcio-health-checking` pip packages installed
- [ ] Create directory structure: `proto/chat/`, `proto/bot/`, `go/gen/`, `py/gen/`, `go/chat-server/`, `py/bot-service/`
- [ ] `[Go]` `go mod init` in `go/`
- [ ] `[Go]` Add `google.golang.org/grpc` and `google.golang.org/protobuf` to `go.mod`
- [ ] `[Py]` Create `py/requirements.txt`
- [ ] Create `go/Makefile` with `proto-gen` target
- [ ] Create `py/Makefile` with `proto-gen` target

**Concepts covered:** project structure, toolchain setup

---

## Phase 1 — Protocol Buffers: Core

- [ ] `[Proto]` Write `proto/chat/chat.proto`
  - [ ] syntax = "proto3"
  - [ ] package and Go/Python package options
  - [ ] `User` message: scalar types (string, int64, bool), field numbering
  - [ ] `Room` message: nested message (`RoomConfig`), enum (`RoomType`)
  - [ ] `Message` message: `oneof` content (text, file ref), `map` for reactions, `repeated` for tags
  - [ ] `Timestamp` usage from `google/protobuf/timestamp.proto` (well-known type)
  - [ ] `ChatService` service stub (empty methods for now)
- [ ] `[Proto]` Write `proto/bot/bot.proto`
  - [ ] `BotService` service stub
  - [ ] `ModerationResult` message with enum `Verdict`
  - [ ] import `chat/chat.proto` for shared message types
- [ ] `[Proto]` Add `reserved` fields and `reserved` names to `Message` to demo schema evolution
- [ ] `[Go]` Run codegen, verify `go/gen/` is populated
- [ ] `[Py]` Run codegen, verify `py/gen/` is populated
- [ ] `[Go]` Write a throwaway `main.go` that constructs proto structs and prints them — confirm serialization works
- [ ] `[Py]` Write a throwaway `scratch.py` that does the same in Python

**Concepts covered:** .proto syntax, scalar/complex types, field numbering, nested messages, enums, oneof, map, repeated, well-known types, imports, packages, reserved fields, schema evolution, code generation, protoc plugins

---

## Phase 2 — gRPC Basics: Unary RPC

- [ ] `[Proto]` Add unary methods to `ChatService`:
  - `CreateRoom(CreateRoomRequest) returns (Room)`
  - `GetRoom(GetRoomRequest) returns (Room)`
  - `SendMessage(SendMessageRequest) returns (SendMessageResponse)`
  - `GetUser(GetUserRequest) returns (User)`
- [ ] `[Proto]` Add unary methods to `BotService`:
  - `ModerateMessage(ModerateRequest) returns (ModerationResult)`
  - `GetBotStats(StatsRequest) returns (StatsResponse)`
- [ ] Regenerate code in Go and Python
- [ ] `[Go]` Implement `ChatServer` struct implementing the `ChatServiceServer` interface
  - [ ] `CreateRoom` handler — stores room in memory map
  - [ ] `GetRoom` handler — returns from memory map
  - [ ] `SendMessage` handler — appends to room message list
  - [ ] `GetUser` handler
- [ ] `[Go]` Wire up `grpc.NewServer()` and register `ChatServer`, start listening on `:50051`
- [ ] `[Py]` Implement `BotServicer` class implementing the generated servicer interface
  - [ ] `ModerateMessage` handler — simple keyword check
  - [ ] `GetBotStats` handler
- [ ] `[Py]` Wire up Python gRPC server on `:50052`
- [ ] `[Go]` Write a simple Go client (`go/chat-server/client/`) that calls `CreateRoom` and `SendMessage`
- [ ] `[Py]` Write a simple Python client (`py/bot-service/client.py`) that calls `GetBotStats`
- [ ] Manually test: run Go server, run Python server, run each client, see responses

**Concepts covered:** service definitions, unary RPC, generated stubs, server interfaces, channels, handlers, client stub creation, basic request/response lifecycle

---

## Phase 3 — gRPC Basics: All Streaming Types

- [ ] `[Proto]` Add streaming methods to `ChatService`:
  - `WatchRoom(WatchRoomRequest) returns (stream Message)` — server streaming
  - `UploadFile(stream FileChunk) returns (UploadResult)` — client streaming
  - `Chat(stream ChatMessage) returns (stream ChatMessage)` — bidirectional streaming
- [ ] `[Proto]` Add server streaming to `BotService`:
  - `StreamBotEvents(BotEventRequest) returns (stream BotEvent)`
- [ ] Regenerate code
- [ ] `[Go]` Implement `WatchRoom` — server sends a stream of messages (use a ticker or channel internally)
- [ ] `[Go]` Implement `UploadFile` — server reads stream of chunks, assembles, returns result
- [ ] `[Go]` Implement `Chat` — bidirectional: read message from client, fan out to room watchers, echo back
- [ ] `[Py]` Implement `StreamBotEvents` — yields a stream of bot activity events
- [ ] `[Go]` Write client code exercising each streaming type with comments explaining each pattern
- [ ] `[Py]` Write Python client code that calls `WatchRoom` (consuming a Go server stream)
- [ ] `[Py]` Write Python client code that calls `Chat` (bidirectional with Go server)

**Concepts covered:** server streaming, client streaming, bidirectional streaming, stream lifecycle, reading/writing streams, generated stream interfaces, stream vs unary differences

---

## Phase 4 — HTTP/2 & Channel Configuration

- [ ] `[Go]` Add keepalive parameters to `grpc.NewServer()`:
  - `MaxConnectionIdle`, `MaxConnectionAge`, `Time`, `Timeout`
- [ ] `[Go]` Add keepalive to the client `grpc.Dial()` / `grpc.NewClient()`
- [ ] `[Py]` Add keepalive options to Python channel and server via `options=[]`
- [ ] `[Go]` Configure `MaxRecvMsgSize` and `MaxSendMsgSize`
- [ ] Add comments explaining: multiplexing, binary framing, stream IDs, flow control windows
- [ ] `[Go]` Log or print connection events to observe channel reuse vs new connections

**Concepts covered:** HTTP/2 multiplexing, binary framing, keepalive, channel config, connection lifecycle, flow control at transport level

---

## Phase 5 — Client-Side: Deadlines, Retries, Metadata, Load Balancing

- [ ] `[Go]` Add deadline to every client call using `context.WithTimeout`
- [ ] `[Py]` Add deadline to Python client calls via `timeout=` parameter
- [ ] `[Go]` Demo cancellation: cancel a context mid-stream, observe server-side `ctx.Done()`
- [ ] `[Go]` Add service config JSON with retry policy for `SendMessage`:
  - `maxAttempts`, `initialBackoff`, `retryableStatusCodes: [UNAVAILABLE]`
- [ ] `[Go]` Add round-robin load balancing policy to channel via service config
- [ ] `[Go]` Demo outgoing metadata: attach `x-room-id` and `x-request-id` headers on client call
- [ ] `[Go]` Read incoming metadata on server side, log it
- [ ] `[Py]` Add metadata to Python client calls via `metadata=` parameter
- [ ] `[Go]` Read trailers from server response

**Concepts covered:** deadlines, timeouts, cancellation propagation, retry policies, retryable status codes, backoff, round-robin load balancing, service config, metadata headers, metadata trailers

---

## Phase 6 — Server-Side: Interceptors, Graceful Shutdown, Health Checks

- [ ] `[Go]` Write a unary server interceptor for request logging (log method, duration, status)
- [ ] `[Go]` Write a stream server interceptor for logging stream open/close
- [ ] `[Go]` Chain both interceptors using `grpc.ChainUnaryInterceptor` / `grpc.ChainStreamInterceptor`
- [ ] `[Py]` Write a Python unary interceptor for logging (using `grpc.ServerInterceptor`)
- [ ] `[Go]` Implement graceful shutdown: catch `SIGINT`/`SIGTERM`, call `server.GracefulStop()`
- [ ] `[Py]` Implement graceful shutdown in Python server
- [ ] `[Go]` Register gRPC health service (`grpc_health_v1`) and implement health checks
- [ ] `[Py]` Register gRPC health service in Python server
- [ ] Test health check with `grpcurl` (see Phase 11)
- [ ] `[Go]` Enable server reflection (`reflection.Register(server)`)

**Concepts covered:** unary interceptors, stream interceptors, middleware chains, lifecycle management, graceful shutdown, health check protocol, server reflection

---

## Phase 7 — Error Handling: Status Codes & Rich Errors

- [ ] `[Go]` Return typed gRPC errors from handlers using `status.Errorf(codes.NotFound, ...)`
- [ ] `[Go]` Handle all relevant codes: `OK`, `INVALID_ARGUMENT`, `NOT_FOUND`, `UNAUTHENTICATED`, `PERMISSION_DENIED`, `INTERNAL`, `UNAVAILABLE`, `DEADLINE_EXCEEDED`
- [ ] `[Go]` Build a rich error using `status.New(...).WithDetails(...)` with a proto payload (e.g. `ErrorInfo` from `google/rpc/error_details.proto`)
- [ ] `[Go]` On client side, unwrap status error, extract details
- [ ] `[Py]` Return gRPC errors from Python servicer using `context.abort(grpc.StatusCode.X, "msg")`
- [ ] `[Py]` Catch and inspect gRPC errors on the Python client side
- [ ] Add a demo that triggers each error code intentionally and handles it

**Concepts covered:** gRPC status model, status codes, error wrapping, rich errors, structured error details, client-side error inspection, cross-language error handling

---

## Phase 8 — Streaming Deep Dive: Flow Control & Backpressure

- [ ] `[Go]` In `Chat` bidi handler, add a slow consumer simulation: `time.Sleep` before each send
- [ ] `[Go]` Observe/log when `Send()` blocks due to flow control window
- [ ] `[Go]` In `WatchRoom`, demo cancellation: stop sending when `stream.Context().Done()` fires
- [ ] `[Go]` In `UploadFile`, handle a large number of chunks; log chunk count, total bytes
- [ ] `[Py]` In Python `StreamBotEvents`, demo a generator that yields at controlled rate
- [ ] `[Py]` In Python client consuming `WatchRoom`, demo breaking out of the loop on condition
- [ ] Add comments explaining: gRPC flow control windows, what blocks a `Send()`, message ordering guarantee

**Concepts covered:** flow control, backpressure, buffering, message ordering, stream cancellation from both sides, partial responses, chunked uploads

---

## Phase 9 — Security: TLS, mTLS, JWT

- [ ] Generate self-signed certs for local dev (using `openssl` or Go's `crypto/tls` tooling)
  - `certs/ca.crt`, `certs/server.crt`, `certs/server.key`
  - `certs/client.crt`, `certs/client.key` (for mTLS)
- [ ] `[Go]` Enable TLS on the server with `credentials.NewServerTLSFromFile`
- [ ] `[Go]` Enable TLS on the Go client with `credentials.NewClientTLSFromFile`
- [ ] `[Py]` Enable TLS on Python channel with `grpc.ssl_channel_credentials`
- [ ] `[Py]` Enable TLS on Python server with `grpc.ssl_server_credentials`
- [ ] `[Go]` Enable mTLS: server requires client cert, verify with CA
- [ ] `[Py]` Enable mTLS on Python side
- [ ] `[Go]` Implement JWT auth interceptor on server: extract token from metadata, validate
- [ ] `[Go]` Implement `PerRPCCredentials` on client: attach JWT to every call
- [ ] `[Py]` Implement JWT attach on Python client via metadata, validate on Python server interceptor
- [ ] Demo unauthenticated call → `UNAUTHENTICATED` status code

**Concepts covered:** TLS, mTLS, certificates, `PerRPCCredentials`, JWT auth, OAuth token pattern, interceptor-based auth, `UNAUTHENTICATED` error

---

## Phase 10 — Observability: Logging, Metrics, Tracing

- [ ] `[Go]` Upgrade interceptors to structured logging using `log/slog` (stdlib) with fields: method, duration, status, request_id
- [ ] `[Go]` Add correlation ID: generate in client interceptor, propagate in metadata, log on server
- [ ] `[Py]` Add structured logging to Python interceptor with same fields
- [ ] `[Go]` Add OpenTelemetry tracing: instrument server with `otelgrpc.UnaryServerInterceptor`
- [ ] `[Go]` Add OpenTelemetry tracing on client: `otelgrpc.UnaryClientInterceptor`
- [ ] `[Go]` Export traces to stdout (OTLP stdout exporter) — no infra needed
- [ ] `[Py]` Add basic OpenTelemetry tracing to Python server and client
- [ ] `[Go]` Add basic manual metrics: count requests per method, track latency histogram using a simple in-memory map (no Prometheus infra needed — just log them)

**Concepts covered:** structured logging, correlation IDs, distributed tracing, OpenTelemetry, request counts, latency measurement, stream metrics

---

## Phase 11 — Ecosystem Tools: grpcurl, grpcui, Health, Benchmarking

- [ ] Use `grpcurl` to list all services (requires server reflection from Phase 6)
  ```bash
  grpcurl -plaintext localhost:50051 list
  ```
- [ ] Use `grpcurl` to call `CreateRoom` unary
- [ ] Use `grpcurl` to call `WatchRoom` and observe streaming output
- [ ] Use `grpcurl` to check health endpoint
- [ ] Install `grpcui` and open the browser UI against the Go server
- [ ] Install `ghz` and run a basic load test against `SendMessage`:
  ```bash
  ghz --insecure --call chat.ChatService.SendMessage -d '{"room_id":"r1","content":"hi"}' localhost:50051
  ```
- [ ] Document all commands used in `TOOLS.md`

**Concepts covered:** server reflection, dynamic service discovery, grpcurl, grpcui, health protocol, benchmarking, wire inspection

---

## Phase 12 — Performance: Compression, Message Sizing, Keepalive Tuning

- [ ] `[Go]` Enable gzip compression on server and client: `grpc.UseCompressor(gzip.Name)`
- [ ] `[Py]` Enable compression on Python channel: `compression=grpc.Compression.Gzip`
- [ ] `[Go]` Compare message sizes with and without compression using a large `UploadFile` stream — log bytes in/out
- [ ] `[Go]` Tune keepalive params for a high-frequency streaming scenario (shorter ping interval)
- [ ] `[Go]` Demo message batching in `Chat`: buffer N messages client-side before sending
- [ ] Add comments comparing protobuf binary size to equivalent JSON size for a `Message`

**Concepts covered:** gzip compression, per-message compression, protobuf binary efficiency vs JSON, keepalive tuning, batching, message sizing

---

## Phase 13 — Advanced: Custom Codec, Name Resolution

- [ ] `[Go]` Register a custom codec that wraps the default protobuf codec with logging (to observe encode/decode)
- [ ] `[Go]` Demo DNS-based name resolution by pointing the client at `dns:///localhost:50051`
- [ ] `[Go]` Create a simple static name resolver that returns a hardcoded list of addresses (two instances of the same server on different ports) to demo client-side load balancing across them

**Concepts covered:** custom codecs, name resolution, DNS resolver, static resolver, service discovery concept

---

## Phase 14 — Testing

- [ ] `[Go]` Unit test each handler using `google.golang.org/grpc/test/bufconn` (in-process server, no real port)
- [ ] `[Go]` Mock the Python bot client using a generated mock (`mockgen` or hand-written)
- [ ] `[Go]` Integration test: spin up real Go server in `TestMain`, run full call sequences
- [ ] `[Py]` Unit test Python servicer methods directly (no gRPC overhead)
- [ ] `[Py]` Integration test: spin up Python server in test, connect real client
- [ ] `[Go]` Demo contract test: validate a `chat.proto` field is always present using a proto validator

**Concepts covered:** unit testing, bufconn, mocking, integration testing, real gRPC servers in tests, contract/schema testing

---

## Phase 15 — Patterns

- [ ] `[Go]` Request aggregation: `GetRoomSummary` unary that internally fans out to multiple in-memory data sources and aggregates the response
- [ ] `[Go]` Fanout/fanin: when a message is sent, broadcast it to all active `WatchRoom` subscribers (implement a simple in-memory pub/sub hub)
- [ ] `[Go]` Event streaming pattern: `Chat` bidi stream as an event bus — any message type can be sent (use `oneof` in proto)
- [ ] `[Go]` Demo anti-pattern then fix it: a single giant proto message vs. split messages; a chatty RPC vs. a batched one
- [ ] `[Py]` Python bot subscribes to `WatchRoom`, calls `ModerateMessage` on each, then calls `SendMessage` back — a complete service-to-service event-driven loop

**Concepts covered:** request aggregation, fanout/fanin, pub/sub over streaming, event streaming, oneof for polymorphic messages, common anti-patterns

---

## Completion Checklist

After all phases are done, verify:

- [ ] All four RPC types working between Go and Python
- [ ] Both services act as server and client simultaneously
- [ ] TLS and JWT auth on all connections
- [ ] Interceptors logging every call in both services
- [ ] Health checks passing in both services
- [ ] grpcurl can introspect both services
- [ ] All unit and integration tests pass
- [ ] Every concept from the learning syllabus has at least one line of working code pointing to it
