PROTO_DIR := ../proto
GEN_DIR   := ./gen
PYTHON    := venv/Scripts/python

.PHONY: proto run-server run-client install

# Generate Python code from all .proto files
proto:
	$(PYTHON) -m grpc_tools.protoc \
		--proto_path=$(PROTO_DIR) \
		--python_out=$(GEN_DIR) \
		--grpc_python_out=$(GEN_DIR) \
		chat/chat.proto bot/bot.proto

run-server:
	$(PYTHON) bot-service/server.py

run-client:
	$(PYTHON) bot-service/client.py

install:
	python -m venv venv
	$(PYTHON) -m pip install -r requirements.txt
