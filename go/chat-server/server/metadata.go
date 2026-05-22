// metadata.go — reading incoming metadata and writing response trailers.
//
// ── What is gRPC metadata? ────────────────────────────────────────────────────
//
// Metadata is key/value pairs sent alongside an RPC, separate from the proto
// message payload. Think of it as HTTP headers/trailers but for gRPC.
//
//   Incoming metadata (headers) — sent by the client at the start of the call.
//     Carried in the HTTP/2 HEADERS frame that opens the stream.
//     Examples: auth tokens, request IDs, room IDs, language preferences.
//
//   Outgoing metadata (headers) — server sends at the start of the response.
//     Must be sent before the first message (grpc.SendHeader) or they're
//     flushed automatically with the first stream.Send() / return value.
//
//   Trailers — server sends at the end of the call (after the last message).
//     Carried in the HTTP/2 HEADERS frame with END_STREAM flag.
//     Trailers are the only place the final gRPC status code travels.
//     Use grpc.SetTrailer(ctx, md) to attach custom trailer key/values.
//     Client reads them *after* the RPC returns via grpc.Trailer(&md).
//
// Key naming rules:
//   - lowercase only
//   - keys ending in "-bin" carry binary (base64-encoded) values
//   - all other keys are UTF-8 strings
package server

import (
	"context"

	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
)

const (
	MetaRequestID = "x-request-id"
	MetaRoomID    = "x-room-id"
)

// ExtractIncomingMeta reads well-known keys from the incoming call metadata.
// Returns empty strings if the keys are absent.
func ExtractIncomingMeta(ctx context.Context) (requestID, roomID string) {
	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		return
	}
	if vals := md.Get(MetaRequestID); len(vals) > 0 {
		requestID = vals[0]
	}
	if vals := md.Get(MetaRoomID); len(vals) > 0 {
		roomID = vals[0]
	}
	return
}

// SetResponseHeader sends initial response metadata (headers) to the client.
// Must be called before the first message is written.
// After the first Send / return, headers are flushed automatically.
func SetResponseHeader(ctx context.Context, pairs ...string) error {
	md := metadata.Pairs(pairs...)
	return grpc.SendHeader(ctx, md)
}

// SetTrailer attaches metadata that will be sent in the HTTP/2 trailers frame
// at the end of the call. Clients read this after the RPC returns.
// Safe to call multiple times — values are merged.
func SetTrailer(ctx context.Context, pairs ...string) {
	md := metadata.Pairs(pairs...)
	grpc.SetTrailer(ctx, md)
}
