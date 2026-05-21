PROTO_DIR := ../proto
GEN_DIR   := ./gen

.PHONY: proto run-server run-client tidy

# Generate Go code from all .proto files
proto:
	protoc \
		--proto_path=$(PROTO_DIR) \
		--go_out=$(GEN_DIR) --go_opt=paths=source_relative \
		--go-grpc_out=$(GEN_DIR) --go-grpc_opt=paths=source_relative \
		chat/chat.proto bot/bot.proto

run-server:
	go run ./chat-server/main.go

tidy:
	go mod tidy
