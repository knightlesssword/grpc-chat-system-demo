// service_config.go — gRPC service configuration for retry and load balancing.
//
// ── What is a service config? ─────────────────────────────────────────────────
//
// A service config is a JSON document (defined in grpc/service_config.proto)
// that tells the gRPC client how to behave per-service or per-method:
//   - which load-balancing policy to use
//   - whether and how to retry failed RPCs
//   - per-method timeouts
//
// In production it is typically fetched from DNS TXT records or a service
// discovery system so clients pick it up without a redeploy.
// Here we hard-code it via WithDefaultServiceConfig for simplicity.
//
// ── Retry policy ─────────────────────────────────────────────────────────────
//
// gRPC retries are transparent to the application code — the stub just returns
// success on the first attempt that works.
//
// Key fields:
//   maxAttempts       — total tries including the first (max 5, per gRPC spec)
//   initialBackoff    — wait this long before retry #1
//   maxBackoff        — cap on exponential growth
//   backoffMultiplier — multiply wait time by this after each failure
//   retryableStatusCodes — only retry on these codes; never retry on e.g. INVALID_ARGUMENT
//
// UNAVAILABLE is the canonical "server is temporarily down / restarting" code.
// DEADLINE_EXCEEDED is intentionally excluded — retrying a timed-out call would
// re-submit work that may have already completed, causing duplicates.
//
// ── Load balancing ────────────────────────────────────────────────────────────
//
// round_robin: the channel maintains a connection to every resolved address
// and distributes RPCs across them in order. Each RPC goes to the next address
// in the list. For a single address it degrades to pick_first (one connection).
//
// pick_first (default): always use the first resolved address; fail over to
// the next only if the first is down.
//
// The balancer only matters when the name resolver returns multiple addresses
// (e.g. DNS with multiple A records, or a custom resolver — see Phase 13).
package config

// DefaultServiceConfig is passed to grpc.WithDefaultServiceConfig().
// The client uses this JSON if no service config arrives from the name resolver.
const DefaultServiceConfig = `{
  "loadBalancingConfig": [
    { "round_robin": {} }
  ],
  "methodConfig": [
    {
      "name": [
        { "service": "chat.ChatService", "method": "SendMessage" },
        { "service": "chat.ChatService", "method": "CreateRoom" },
        { "service": "chat.ChatService", "method": "GetRoom" },
        { "service": "chat.ChatService", "method": "GetUser" }
      ],
      "retryPolicy": {
        "maxAttempts": 3,
        "initialBackoff": "0.1s",
        "maxBackoff": "1s",
        "backoffMultiplier": 2.0,
        "retryableStatusCodes": ["UNAVAILABLE"]
      },
      "timeout": "5s"
    }
  ]
}`
