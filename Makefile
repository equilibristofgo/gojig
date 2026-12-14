.PHONY: build test lint status up-qwen35-9b up-qwen35-9b-vulkan up-7b up-14b down docs-build docs-serve

MODELS_DIR ?= ./models
LLAMA_PORT ?= 8081

build:
	@mkdir -p bin
	go build -o bin/gojig ./cmd/gojig
	go build -o bin/ovms-tool-proxy ./cmd/ovms-tool-proxy

test:
	go test -race ./internal/...

lint:
	golangci-lint run ./...

status:
	./status_services.sh

up-qwen35-9b:
	MODELS_DIR=$(MODELS_DIR) LLAMA_PORT=$(LLAMA_PORT) docker compose --profile sycl-qwen35-9b up -d
	@echo "Waiting for llama.cpp SYCL (qwen3.5:9b) on http://localhost:$(LLAMA_PORT)/health ..."
	@for i in $$(seq 1 120); do \
		if curl -sf http://localhost:$(LLAMA_PORT)/health >/dev/null 2>&1; then \
			echo "READY: http://localhost:$(LLAMA_PORT)/v1/chat/completions (model: qwen3.5:9b, SYCL)"; \
			exit 0; \
		fi; \
		sleep 1; \
	done; \
	echo "Timed out waiting for llama-server; check 'docker logs gojig-qwen35-9b'" && exit 1

up-qwen35-9b-vulkan:
	MODELS_DIR=$(MODELS_DIR) LLAMA_PORT=$(LLAMA_PORT) docker compose --profile vulkan-qwen35-9b up -d
	@echo "Waiting for llama.cpp Vulkan (qwen3.5:9b) on http://localhost:$(LLAMA_PORT)/health ..."
	@for i in $$(seq 1 30); do \
		if curl -sf http://localhost:$(LLAMA_PORT)/health >/dev/null 2>&1; then \
			echo "READY: http://localhost:$(LLAMA_PORT)/v1/chat/completions (model: qwen3.5:9b, Vulkan)"; \
			exit 0; \
		fi; \
		sleep 1; \
	done; \
	echo "Timed out waiting for llama-server; check 'docker logs gojig-qwen35-9b-vulkan'" && exit 1

up-7b:
	MODELS_DIR=$(MODELS_DIR) LLAMA_PORT=$(LLAMA_PORT) docker compose --profile vulkan-7b up -d
	@echo "Waiting for llama.cpp (qwen2.5-coder:7b) on http://localhost:$(LLAMA_PORT)/health ..."
	@for i in $$(seq 1 30); do \
		if curl -sf http://localhost:$(LLAMA_PORT)/health >/dev/null 2>&1; then \
			echo "READY: http://localhost:$(LLAMA_PORT)/v1/chat/completions (model: qwen2.5-coder:7b)"; \
			exit 0; \
		fi; \
		sleep 1; \
	done; \
	echo "Timed out waiting for llama-server; check 'docker logs gojig-llama-7b'" && exit 1

up-14b:
	MODELS_DIR=$(MODELS_DIR) LLAMA_PORT=$(LLAMA_PORT) docker compose --profile vulkan-14b up -d

down:
	docker compose --profile sycl-qwen35-9b --profile vulkan-qwen35-9b --profile vulkan-7b --profile vulkan-14b --profile ranger down

docs-build:
	./scripts/antora_preview.sh --build-only

docs-serve:
	./scripts/antora_preview.sh --port $${ANTORA_PORT:-8090}
