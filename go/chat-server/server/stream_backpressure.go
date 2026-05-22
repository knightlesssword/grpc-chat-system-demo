// stream_backpressure.go — flow control, backpressure, and message ordering.
//
// ── HTTP/2 flow control in gRPC ───────────────────────────────────────────────
//
// Every HTTP/2 connection has two layers of flow control:
//
//   Connection-level window  — total bytes allowed in-flight across ALL streams
//                              on this TCP connection.
//   Stream-level window      — bytes allowed in-flight on ONE specific stream
//                              (i.e. one gRPC call).
//
// Both sides start with a window of 65535 bytes (HTTP/2 spec minimum).
// gRPC raises this to ~1 MB by default (see config/options.go).
//
// When a sender calls stream.Send(msg):
//  1. The message is serialised to bytes (proto encoding).
//  2. The bytes are split into HTTP/2 DATA frames.
//  3. Each frame is subtracted from the sender's copy of the receiver's window.
//  4. If the window reaches zero, Send() BLOCKS waiting for the receiver to
//     send a WINDOW_UPDATE frame acknowledging consumed bytes.
//  5. Once the receiver reads from the stream (Recv()), it sends WINDOW_UPDATE,
//     refilling the sender's window and unblocking Send().
//
// So: a slow Recv() caller causes Send() to block. This is backpressure —
// the consumer controls the producer's speed without any application-level code.
// It is the network equivalent of a buffered Go channel blocking a sender.
//
// ── Our pub/sub hub and backpressure ─────────────────────────────────────────
//
// In hub.go, each subscriber has a buffered channel (cap 64).
// hub.publish() is non-blocking — it drops messages for full channels rather
// than blocking all other subscribers waiting for one slow one.
//
// The WatchRoom goroutine reads from that channel and calls stream.Send().
// If stream.Send() blocks (HTTP/2 window full), the hub channel fills up.
// Once the channel is full, new messages are dropped for that subscriber.
//
// This is a deliberate trade-off: one slow client cannot stall the entire room.
//
// ── Message ordering guarantee ────────────────────────────────────────────────
//
// gRPC guarantees message ordering WITHIN a single stream:
//   - Messages arrive in the order they were sent.
//   - There is no reordering by the transport.
//
// Across different streams or different calls, no ordering guarantee exists.
// If two goroutines each call SendMessage concurrently, the order in which
// their messages land in the room history is determined by whichever goroutine
// acquires the store mutex first.
//
// ── What context cancellation does to a stream ────────────────────────────────
//
// When a client cancels its context (or the deadline expires):
//  1. The client sends an HTTP/2 RST_STREAM frame with error code CANCEL.
//  2. The server's stream.Context().Done() channel is closed.
//  3. The next stream.Send() call returns a non-nil error.
//  4. stream.Recv() also returns an error.
//
// The server handler should check ctx.Done() in any select loop so it exits
// cleanly rather than blocking forever on a dead stream.
package server

// This file is intentionally documentation-only (no runnable code).
// The concepts described here are demonstrated in:
//   - server/stream.go       : WatchRoom select on ctx.Done(), hub drop logic
//   - server/hub.go          : non-blocking publish, slow-consumer drop
//   - client/backpressure_demo.go : observable slow-consumer and cancellation demos
