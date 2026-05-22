// compression.go — gzip compression for gRPC messages.
//
// ── How gRPC compression works ────────────────────────────────────────────────
//
// Compression is negotiated per-message, not per-connection.
// The client announces it via the grpc-encoding header; the server acknowledges
// via grpc-accept-encoding. Each DATA frame may be compressed independently.
//
// Wire format for a compressed message:
//   Byte 0:   1 (compressed flag)
//   Bytes 1-4: uint32 big-endian length of compressed payload
//   Bytes 5+:  gzip-compressed proto bytes
//
// For uncompressed:
//   Byte 0:   0
//   Bytes 1-4: uint32 big-endian length of raw proto bytes
//   Bytes 5+:  raw proto bytes
//
// ── When compression helps ────────────────────────────────────────────────────
//
// Good candidates:
//   - Large text fields (long chat messages, logs, JSON blobs inside proto)
//   - Repeated fields with many similar strings
//   - Streaming RPCs that transfer lots of data (UploadFile, WatchRoom)
//
// Poor candidates:
//   - Small messages (< 1KB): compression overhead exceeds savings
//   - Already-compressed data (images, video, zip files)
//   - High-frequency tiny pings (keepalive, health checks)
//
// ── Protobuf binary vs JSON size ─────────────────────────────────────────────
//
// For a chat.Message with:
//   id:        "msg-abc12345"       (12 bytes)
//   room_id:   "room-12345678"      (14 bytes)
//   sender_id: "user-1"             (6 bytes)
//   content:   text "Hello, world!" (13 bytes)
//   status:    MESSAGE_STATUS_SENT  (enum = 1 byte on wire)
//   sent_at:   Timestamp            (10 bytes)
//
// Protobuf encoding: ~75 bytes
// JSON encoding:    ~180 bytes  (~2.4x larger)
//
// With gzip on protobuf: ~90 bytes (overhead exceeds savings for small messages)
// With gzip on JSON:     ~130 bytes (still larger than raw protobuf)
//
// Rule: for small messages protobuf binary alone beats gzip-JSON every time.
// Compression starts paying off when messages are > ~1-2 KB.
package config

import (
	// Importing this package registers the gzip compressor with gRPC's codec
	// registry via its init() function. After this import, both client and
	// server can negotiate gzip compression automatically.
	_ "google.golang.org/grpc/encoding/gzip"

	"google.golang.org/grpc"
)

// WithClientCompression adds gzip compression to all outgoing calls.
// Add this to ClientOptions() extra opts when you want compression on a client.
//
// The server does NOT need any special option — it auto-detects the
// grpc-encoding header and decompresses using the registered codec.
func WithClientCompression() grpc.DialOption {
	return grpc.WithDefaultCallOptions(
		grpc.UseCompressor("gzip"),
	)
}
