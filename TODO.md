# gRPC Chat System

Work is split into phases. Each phase is runnable on its own before moving to the next.
Complete phases in order — later phases build on earlier ones.

Legend: `[Go]` = work in `go/`, `[Py]` = work in `py/`, `[Proto]` = work in `proto/`

---

## Phase 0 — Project Scaffold & Toolchain ✅

- [x] Verify `protoc` is installed and on PATH
- [x] Verify `protoc-gen-go` and `protoc-gen-go-grpc` are installed and on PATH
- [x] Verify `grpcio`, `grpcio-tools`, `grpcio-reflection`, `grpcio-health-checking` pip packages installed
- [x] Create directory structure: `proto/chat/`, `proto/bot/`, `go/gen/`, `py/gen/`, `go/chat-server/`, `py/bot-service/`
- [x] `[Go]` `go mod init` in `go/`
- [x] `[Go]` Add `google.golang.org/grpc` and `google.golang.org/protobuf` to `go.mod`
- [x] `[Py]` Create `py/requirements.txt`
- [x] Create `go/Makefile` with `proto-gen` target
- [x] Create `py/Makefile` with `proto-gen` target

**Concepts covered:** project structure, toolchain setup

---

## Phase 1 — Protocol Buffers: Core ✅

- [x] `[Proto]` Write `proto/chat/chat.proto`
  - [x] syntax = "proto3"
  - [x] package and Go/Python package options
  - [x] `User` message: scalar types (string, int64, bool), field numbering
  - [x] `Room` message: nested message (`RoomConfig`), enum (`RoomType`)
  - [x] `Message` message: `oneof` content (text, file ref), `map` for reactions, `repeated` for tags
  - [x] `Timestamp` usage from `google/protobuf/timestamp.proto` (well-known type)
  - [x] `ChatService` service stub (empty methods for now)
- [x] `[Proto]` Write `proto/bot/bot.proto`
  - [x] `BotService` service stub
  - [x] `ModerationResult` message with enum `Verdict`
  - [x] import `chat/chat.proto` for shared message types
- [x] `[Proto]` Add `reserved` fields and `reserved` names to `Message` to demo schema evolution
- [x] `[Go]` Run codegen, verify `go/gen/` is populated
- [x] `[Py]` Run codegen, verify `py/gen/` is populated
- [x] `[Go]` Write a throwaway `main.go` that constructs proto structs and prints them — confirm serialization works
- [x] `[Py]` Write a throwaway `scratch.py` that does the same in Python

**Concepts covered:** .proto syntax, scalar/complex types, field numbering, nested messages, enums, oneof, map, repeated, well-known types, imports, packages, reserved fields, schema evolution, code generation, protoc plugins

---

## Phase 2 — gRPC Basics: Unary RPC ✅

- [x] `[Proto]` Add unary methods to `ChatService`:
  - `CreateRoom(CreateRoomRequest) returns (Room)`
  - `GetRoom(GetRoomRequest) returns (Room)`
  - `SendMessage(SendMessageRequest) returns (SendMessageResponse)`
  - `GetUser(GetUserRequest) returns (User)`
- [x] `[Proto]` Add unary methods to `BotService`:
  - `ModerateMessage(ModerateRequest) returns (ModerationResult)`
  - `GetBotStats(StatsRequest) returns (StatsResponse)`
- [x] Regenerate code in Go and Python
- [x] `[Go]` Implement `ChatServer` struct implementing the `ChatServiceServer` interface
  - [x] `CreateRoom` handler — stores room in memory map
  - [x] `GetRoom` handler — returns from memory map
  - [x] `SendMessage` handler — appends to room message list
  - [x] `GetUser` handler
- [x] `[Go]` Wire up `grpc.NewServer()` and register `ChatServer`, start listening on `:50051`
- [x] `[Py]` Implement `BotServicer` class implementing the generated servicer interface
  - [x] `ModerateMessage` handler — simple keyword check
  - [x] `GetBotStats` handler
- [x] `[Py]` Wire up Python gRPC server on `:50052`
- [x] `[Go]` Write a simple Go client (`go/chat-server/client/`) that calls `CreateRoom` and `SendMessage`
- [x] `[Py]` Write a simple Python client (`py/bot-service/client.py`) that calls `GetBotStats`
- [x] Manually test: run Go server, run Python server, run each client, see responses

**Concepts covered:** service definitions, unary RPC, generated stubs, server interfaces, channels, handlers, client stub creation, basic request/response lifecycle

---

## Phase 3 — gRPC Basics: All Streaming Types ✅

- [x] `[Proto]` Add streaming methods to `ChatService`:
  - `WatchRoom(WatchRoomRequest) returns (stream Message)` — server streaming
  - `UploadFile(stream FileChunk) returns (UploadResult)` — client streaming
  - `Chat(stream ChatMessage) returns (stream ChatMessage)` — bidirectional streaming
- [x] `[Proto]` Add server streaming to `BotService`:
  - `StreamBotEvents(BotEventRequest) returns (stream BotEvent)`
- [x] Regenerate code
- [x] `[Go]` Implement `WatchRoom` — server sends a stream of messages (use a ticker or channel internally)
- [x] `[Go]` Implement `UploadFile` — server reads stream of chunks, assembles, returns result
- [x] `[Go]` Implement `Chat` — bidirectional: read message from client, fan out to room watchers, echo back
- [x] `[Py]` Implement `StreamBotEvents` — yields a stream of bot activity events
- [x] `[Go]` Write client code exercising each streaming type with comments explaining each pattern
- [x] `[Py]` Write Python client code that calls `WatchRoom` (consuming a Go server stream)
- [x] `[Py]` Write Python client code that calls `Chat` (bidirectional with Go server)

**Concepts covered:** server streaming, client streaming, bidirectional streaming, stream lifecycle, reading/writing streams, generated stream interfaces, stream vs unary differences

---

## Phase 4 — HTTP/2 & Channel Configuration ✅

- [x] `[Go]` Add keepalive parameters to `grpc.NewServer()`:
  - `MaxConnectionIdle`, `MaxConnectionAge`, `Time`, `Timeout`
- [x] `[Go]` Add keepalive to the client `grpc.Dial()` / `grpc.NewClient()`
- [x] `[Py]` Add keepalive options to Python channel and server via `options=[]`
- [x] `[Go]` Configure `MaxRecvMsgSize` and `MaxSendMsgSize`
- [x] Add comments explaining: multiplexing, binary framing, stream IDs, flow control windows
- [x] `[Go]` Log or print connection events to observe channel reuse vs new connections

**Concepts covered:** HTTP/2 multiplexing, binary framing, keepalive, channel config, connection lifecycle, flow control at transport level

---

## Phase 5 — Client-Side: Deadlines, Retries, Metadata, Load Balancing ✅

- [x] `[Go]` Add deadline to every client call using `context.WithTimeout`
- [x] `[Py]` Add deadline to Python client calls via `timeout=` parameter
- [x] `[Go]` Demo cancellation: cancel a context mid-stream, observe server-side `ctx.Done()`
- [x] `[Go]` Add service config JSON with retry policy for `SendMessage`:
  - `maxAttempts`, `initialBackoff`, `retryableStatusCodes: [UNAVAILABLE]`
- [x] `[Go]` Add round-robin load balancing policy to channel via service config
- [x] `[Go]` Demo outgoing metadata: attach `x-room-id` and `x-request-id` headers on client call
- [x] `[Go]` Read incoming metadata on server side, log it
- [x] `[Py]` Add metadata to Python client calls via `metadata=` parameter
- [x] `[Go]` Read trailers from server response

**Concepts covered:** deadlines, timeouts, cancellation propagation, retry policies, retryable status codes, backoff, round-robin load balancing, service config, metadata headers, metadata trailers

---

## Phase 6 — Server-Side: Interceptors, Graceful Shutdown, Health Checks ✅

- [x] `[Go]` Write a unary server interceptor for request logging (log method, duration, status)
- [x] `[Go]` Write a stream server interceptor for logging stream open/close
- [x] `[Go]` Chain both interceptors using `grpc.ChainUnaryInterceptor` / `grpc.ChainStreamInterceptor`
- [x] `[Py]` Write a Python unary interceptor for logging (using `grpc.ServerInterceptor`)
- [x] `[Go]` Implement graceful shutdown: catch `SIGINT`/`SIGTERM`, call `server.GracefulStop()`
- [x] `[Py]` Implement graceful shutdown in Python server
- [x] `[Go]` Register gRPC health service (`grpc_health_v1`) and implement health checks
- [x] `[Py]` Register gRPC health service in Python server
- [x] Test health check with `grpcurl` (see Phase 11)
- [x] `[Go]` Enable server reflection (`reflection.Register(server)`)

**Concepts covered:** unary interceptors, stream interceptors, middleware chains, lifecycle management, graceful shutdown, health check protocol, server reflection

---

## Phase 7 — Error Handling: Status Codes & Rich Errors ✅

- [x] `[Go]` Return typed gRPC errors from handlers using `status.Errorf(codes.NotFound, ...)`
- [x] `[Go]` Handle all relevant codes: `OK`, `INVALID_ARGUMENT`, `NOT_FOUND`, `UNAUTHENTICATED`, `PERMISSION_DENIED`, `INTERNAL`, `UNAVAILABLE`, `DEADLINE_EXCEEDED`
- [x] `[Go]` Build a rich error using `status.New(...).WithDetails(...)` with a proto payload (e.g. `ErrorInfo` from `google/rpc/error_details.proto`)
- [x] `[Go]` On client side, unwrap status error, extract details
- [x] `[Py]` Return gRPC errors from Python servicer using `context.abort(grpc.StatusCode.X, "msg")`
- [x] `[Py]` Catch and inspect gRPC errors on the Python client side
- [x] Add a demo that triggers each error code intentionally and handles it

**Concepts covered:** gRPC status model, status codes, error wrapping, rich errors, structured error details, client-side error inspection, cross-language error handling

---

## Phase 8 — Streaming Deep Dive: Flow Control & Backpressure ✅

- [x] `[Go]` In `Chat` bidi handler, add a slow consumer simulation: `time.Sleep` before each send
- [x] `[Go]` Observe/log when `Send()` blocks due to flow control window
- [x] `[Go]` In `WatchRoom`, demo cancellation: stop sending when `stream.Context().Done()` fires
- [x] `[Go]` In `UploadFile`, handle a large number of chunks; log chunk count, total bytes
- [x] `[Py]` In Python `StreamBotEvents`, demo a generator that yields at controlled rate
- [x] `[Py]` In Python client consuming `WatchRoom`, demo breaking out of the loop on condition
- [x] Add comments explaining: gRPC flow control windows, what blocks a `Send()`, message ordering guarantee

**Concepts covered:** flow control, backpressure, buffering, message ordering, stream cancellation from both sides, partial responses, chunked uploads

---

## Phase 9 — Security: TLS, mTLS, JWT ✅

- [x] Generate self-signed certs for local dev (using `openssl` or Go's `crypto/tls` tooling)
  - `certs/ca.crt`, `certs/server.crt`, `certs/server.key`
  - `certs/client.crt`, `certs/client.key` (for mTLS)
- [x] `[Go]` Enable TLS on the server with `credentials.NewServerTLSFromFile`
- [x] `[Go]` Enable TLS on the Go client with `credentials.NewClientTLSFromFile`
- [x] `[Py]` Enable TLS on Python channel with `grpc.ssl_channel_credentials`
- [x] `[Py]` Enable TLS on Python server with `grpc.ssl_server_credentials`
- [x] `[Go]` Enable mTLS: server requires client cert, verify with CA
- [x] `[Py]` Enable mTLS on Python side
- [x] `[Go]` Implement JWT auth interceptor on server: extract token from metadata, validate
- [x] `[Go]` Implement `PerRPCCredentials` on client: attach JWT to every call
- [x] `[Py]` Implement JWT attach on Python client via metadata, validate on Python server interceptor
- [x] Demo unauthenticated call → `UNAUTHENTICATED` status code

**Concepts covered:** TLS, mTLS, certificates, `PerRPCCredentials`, JWT auth, OAuth token pattern, interceptor-based auth, `UNAUTHENTICATED` error

---

## Phase 10 — Observability: Logging, Metrics, Tracing ✅

- [x] `[Go]` Upgrade interceptors to structured logging using `log/slog` (stdlib) with fields: method, duration, status, request_id
- [x] `[Go]` Add correlation ID: generate in client interceptor, propagate in metadata, log on server
- [x] `[Py]` Add structured logging to Python interceptor with same fields
- [x] `[Go]` Add OpenTelemetry tracing: instrument server with `otelgrpc` stats handler
- [x] `[Go]` Add OpenTelemetry tracing on client: `otelgrpc` client stats handler
- [x] `[Go]` Export traces to stdout (OTLP stdout exporter) — no infra needed
- [x] `[Py]` Add basic OpenTelemetry tracing to Python server and client
- [x] `[Go]` Add basic manual metrics: count requests per method, track latency histogram using a simple in-memory map (no Prometheus infra needed — just log them)

**Concepts covered:** structured logging, correlation IDs, distributed tracing, OpenTelemetry, request counts, latency measurement, stream metrics

---

## Phase 11 — Ecosystem Tools: grpcurl, grpcui, Health, Benchmarking ✅

- [x] Use `grpcurl` to list all services (requires server reflection from Phase 6)
- [x] Use `grpcurl` to call `CreateRoom` unary
- [x] Use `grpcurl` to call `WatchRoom` and observe streaming output
- [x] Use `grpcurl` to check health endpoint
- [x] Install `grpcui` and open the browser UI against the Go server
- [x] Install `ghz` and run a basic load test against `SendMessage`
- [x] Document all commands used in `TOOLS.md`

**Concepts covered:** server reflection, dynamic service discovery, grpcurl, grpcui, health protocol, benchmarking, wire inspection

---

## Phase 12 — Performance: Compression, Message Sizing, Keepalive Tuning ✅

- [x] `[Go]` Enable gzip compression on server and client: `grpc.UseCompressor(gzip.Name)`
- [x] `[Py]` Enable compression on Python channel: `compression=grpc.Compression.Gzip`
- [x] `[Go]` Compare message sizes with and without compression using a large `UploadFile` stream — log bytes in/out
- [x] `[Go]` Tune keepalive params for a high-frequency streaming scenario (shorter ping interval)
- [x] `[Go]` Demo message batching in `Chat`: buffer N messages client-side before sending
- [x] Add comments comparing protobuf binary size to equivalent JSON size for a `Message`

**Concepts covered:** gzip compression, per-message compression, protobuf binary efficiency vs JSON, keepalive tuning, batching, message sizing

---

## Phase 13 — Advanced: Custom Codec, Name Resolution ✅

- [x] `[Go]` Register a custom codec that wraps the default protobuf codec with logging (to observe encode/decode)
- [x] `[Go]` Demo DNS-based name resolution by pointing the client at `dns:///localhost:50051`
- [x] `[Go]` Create a simple static name resolver that returns a hardcoded list of addresses (two instances of the same server on different ports) to demo client-side load balancing across them

**Concepts covered:** custom codecs, name resolution, DNS resolver, static resolver, service discovery concept

---

## Phase 14 — Testing ✅

- [x] `[Go]` Unit test each handler using `google.golang.org/grpc/test/bufconn` (in-process server, no real port)
- [x] `[Go]` Mock the Python bot client using a generated mock (`mockgen` or hand-written)
- [x] `[Go]` Integration test: spin up real Go server in `TestMain`, run full call sequences
- [x] `[Py]` Unit test Python servicer methods directly (no gRPC overhead)
- [x] `[Py]` Integration test: spin up Python server in test, connect real client
- [x] `[Go]` Demo contract test: validate a `chat.proto` field is always present using a proto validator

**Concepts covered:** unit testing, bufconn, mocking, integration testing, real gRPC servers in tests, contract/schema testing

---

## Phase 15 — Patterns ✅

- [x] `[Go]` Request aggregation: `GetRoomSummary` unary that internally fans out to multiple in-memory data sources and aggregates the response
- [x] `[Go]` Fanout/fanin: when a message is sent, broadcast it to all active `WatchRoom` subscribers (implement a simple in-memory pub/sub hub)
- [x] `[Go]` Event streaming pattern: `Chat` bidi stream as an event bus — any message type can be sent (use `oneof` in proto)
- [x] `[Go]` Demo anti-pattern then fix it: a single giant proto message vs. split messages; a chatty RPC vs. a batched one
- [x] `[Py]` Python bot subscribes to `WatchRoom`, calls `ModerateMessage` on each, then calls `SendMessage` back — a complete service-to-service event-driven loop

**Concepts covered:** request aggregation, fanout/fanin, pub/sub over streaming, event streaming, oneof for polymorphic messages, common anti-patterns

---

## Completion Checklist ✅

- [x] All four RPC types working between Go and Python
- [x] Both services act as server and client simultaneously
- [x] TLS and JWT auth on all connections
- [x] Interceptors logging every call in both services
- [x] Health checks passing in both services
- [x] grpcurl can introspect both services
- [x] All unit and integration tests pass
- [x] Every concept from the learning syllabus has at least one line of working code pointing to it
