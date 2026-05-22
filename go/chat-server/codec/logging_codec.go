// codec/logging_codec.go — a custom codec that wraps protobuf and logs encode/decode.
//
// ── What is a gRPC codec? ─────────────────────────────────────────────────────
//
// A codec is responsible for serialising (Marshal) and deserialising (Unmarshal)
// the proto messages that travel over the wire. The default codec is "proto"
// (protobuf binary). gRPC picks the codec based on the content-type header:
//   application/grpc+proto  → "proto" codec
//   application/grpc+json   → "json" codec (if registered)
//
// You can register custom codecs using encoding.RegisterCodec(codec).
// A custom codec must implement the encoding.Codec interface:
//   Name()               string             — codec name (used in content-type)
//   Marshal(v any)       ([]byte, error)    — object → bytes
//   Unmarshal([]byte, v) error              — bytes → object
//
// ── When to write a custom codec ─────────────────────────────────────────────
//
// 1. Observability: log or measure every serialise/deserialise (this file).
// 2. Encryption: wrap proto with an additional encryption layer.
// 3. Alternative formats: MessagePack, FlatBuffers, Avro over gRPC.
// 4. Schema validation: validate before/after marshalling.
//
// ── Important ─────────────────────────────────────────────────────────────────
//
// Replacing the default "proto" codec changes the content-type and breaks
// compatibility with any client that uses the standard codec. Typically you
// register a *new* codec name (e.g. "proto+log") and use it only on specific
// channels, not as a global override.
//
// Here we use name "proto" intentionally to log every call on the demo server —
// purely for educational observation. Remove in production.
package codec

import (
	"fmt"

	"google.golang.org/grpc/encoding"
	"google.golang.org/protobuf/proto"
)

// LoggingCodec wraps the default proto codec and logs every encode/decode.
type LoggingCodec struct {
	inner encoding.Codec
}

// Register replaces the default "proto" codec with the logging version.
// Call this before grpc.NewServer() to instrument all messages on this process.
func Register() {
	// encoding.GetCodec("proto") returns the built-in proto codec.
	// We wrap it so the actual serialisation is still done by protobuf.
	lc := &LoggingCodec{inner: encoding.GetCodec("proto")}
	encoding.RegisterCodec(lc)
	fmt.Println("[codec] LoggingCodec registered — every proto encode/decode will be logged")
}

func (c *LoggingCodec) Name() string { return "proto" }

// Marshal serialises v to protobuf bytes and logs the size.
func (c *LoggingCodec) Marshal(v any) ([]byte, error) {
	b, err := c.inner.Marshal(v)
	if err != nil {
		fmt.Printf("[codec] Marshal error: %v\n", err)
		return nil, err
	}
	// Log the type and size of every outgoing message.
	// In production you'd record this as a metric instead of printing.
	if pm, ok := v.(proto.Message); ok {
		fmt.Printf("[codec] Marshal   type=%-50s bytes=%d\n",
			string(pm.ProtoReflect().Descriptor().FullName()), len(b))
	}
	return b, nil
}

// Unmarshal deserialises bytes into v and logs the size.
func (c *LoggingCodec) Unmarshal(data []byte, v any) error {
	if err := c.inner.Unmarshal(data, v); err != nil {
		fmt.Printf("[codec] Unmarshal error: %v\n", err)
		return err
	}
	if pm, ok := v.(proto.Message); ok {
		fmt.Printf("[codec] Unmarshal type=%-50s bytes=%d\n",
			string(pm.ProtoReflect().Descriptor().FullName()), len(data))
	}
	return nil
}
