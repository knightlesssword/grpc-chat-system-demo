// options.go — HTTP/2 transport and channel configuration for both server and client.
//
// ── Why HTTP/2 matters for gRPC ──────────────────────────────────────────────
//
// gRPC runs exclusively over HTTP/2. Understanding HTTP/2 explains gRPC behaviour:
//
//  Multiplexing
//    A single TCP connection carries many independent "streams" simultaneously.
//    Each gRPC call gets its own HTTP/2 stream (identified by a stream ID).
//    Multiple in-flight RPCs share one connection — no head-of-line blocking
//    (unlike HTTP/1.1 where requests queue behind each other on the same socket).
//
//  Binary framing
//    HTTP/2 breaks data into small binary frames. Each frame has a stream ID,
//    a type (HEADERS, DATA, RST_STREAM, SETTINGS, PING, WINDOW_UPDATE …) and
//    flags. gRPC adds its own 5-byte length-prefix framing inside DATA frames.
//
//  Flow control
//    Both the connection and each individual stream have a "window" (bytes the
//    sender is allowed to transmit before waiting for a WINDOW_UPDATE ack).
//    When a stream.Send() call blocks in Go, it's usually because the HTTP/2
//    flow-control window is full — the receiver hasn't acknowledged yet.
//    Default window is 65535 bytes; gRPC bumps it to 1MB on both sides.
//
//  Headers / Trailers
//    gRPC request metadata → HTTP/2 HEADERS frame at stream start.
//    gRPC response metadata → HTTP/2 HEADERS frame (initial response headers).
//    gRPC status code + trailing metadata → HTTP/2 HEADERS frame with END_STREAM
//    flag (called "trailers" in HTTP/2 spec). This is why you call
//    stream.Trailer() *after* the RPC finishes, not before.
//
//  Keepalive
//    TCP connections look idle between RPCs. Routers/NAT boxes drop idle
//    connections silently after minutes. gRPC keepalive sends HTTP/2 PING
//    frames on a timer so the connection stays alive and both sides detect
//    a dead peer quickly without waiting for the next RPC to fail.
//
// ── Keepalive parameters ──────────────────────────────────────────────────────
//
//  Server-side (keepalive.ServerParameters):
//    MaxConnectionIdle     — close idle connections after this long (reduces
//                            resource leak from abandoned clients)
//    MaxConnectionAge      — close any connection after this long, forcing
//                            client reconnect (useful for rolling deploys)
//    MaxConnectionAgeGrace — after MaxConnectionAge, wait this long for
//                            in-flight RPCs to finish before forcing close
//    Time                  — send a PING if no frames received for this long
//    Timeout               — if no PING ack within this long, close connection
//
//  Client-side (keepalive.ClientParameters):
//    Time                  — send a PING every Time if connection is idle
//    Timeout               — close if no PING ack within this long
//    PermitWithoutStream   — send PINGs even when there are no active RPCs
//                            (keep the connection warm for low-latency first calls)
//
//  EnforcementPolicy (server):
//    Prevents clients from pinging too aggressively and causing CPU load.
//    MinTime — reject PINGs more frequent than this → GOAWAY / ENHANCE_YOUR_CALM
//    PermitWithoutStream — whether to allow client PINGs with no active streams
package config

import (
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/keepalive"
)

// ServerOptions returns the grpc.ServerOption slice to pass to grpc.NewServer().
func ServerOptions() []grpc.ServerOption {
	return []grpc.ServerOption{

		// ── Message size limits ───────────────────────────────────────────────
		// gRPC default is 4MB for receive. Raise or lower based on your payload.
		// Setting both avoids asymmetric limits causing confusing errors.
		grpc.MaxRecvMsgSize(16 * 1024 * 1024), // 16 MB
		grpc.MaxSendMsgSize(16 * 1024 * 1024), // 16 MB

		// ── Keepalive: server parameters ──────────────────────────────────────
		grpc.KeepaliveParams(keepalive.ServerParameters{
			MaxConnectionIdle:     5 * time.Minute,  // close connections idle > 5m
			MaxConnectionAge:      30 * time.Minute, // recycle connections every 30m
			MaxConnectionAgeGrace: 10 * time.Second, // grace period for in-flight RPCs
			Time:                  20 * time.Second, // send PING after 20s of inactivity
			Timeout:               5 * time.Second,  // close if no PING ack within 5s
		}),

		// ── Keepalive: enforcement policy ─────────────────────────────────────
		// Prevents misbehaving clients from DOSing the server with PINGs.
		grpc.KeepaliveEnforcementPolicy(keepalive.EnforcementPolicy{
			MinTime:             10 * time.Second, // reject client PINGs more often than 10s
			PermitWithoutStream: true,             // allow PINGs even with no active RPCs
		}),
	}
}

// ClientOptions returns grpc.DialOption slice to pass to grpc.NewClient().
func ClientOptions(extraOpts ...grpc.DialOption) []grpc.DialOption {
	base := []grpc.DialOption{

		// ── Message size limits (must match or exceed server limits) ──────────
		grpc.WithDefaultCallOptions(
			grpc.MaxCallRecvMsgSize(16 * 1024 * 1024),
			grpc.MaxCallSendMsgSize(16 * 1024 * 1024),
		),

		// ── Keepalive: client parameters ──────────────────────────────────────
		grpc.WithKeepaliveParams(keepalive.ClientParameters{
			Time:                20 * time.Second,
			Timeout:             5 * time.Second,
			PermitWithoutStream: true,
		}),

		// ── Retry + load balancing via service config ─────────────────────────
		// Applied when no config is delivered by the name resolver.
		// See service_config.go for the full JSON and field explanations.
		grpc.WithDefaultServiceConfig(DefaultServiceConfig),
	}

	return append(base, extraOpts...)
}
