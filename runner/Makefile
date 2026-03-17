.PHONY: all build build-api build-worker build-agent test lint clean build-image

GO := go
BINARY_DIR := bin

all: build

build: build-api build-worker build-agent

build-api:
	$(GO) build -o $(BINARY_DIR)/api-server ./cmd/api-server

build-worker:
	$(GO) build -o $(BINARY_DIR)/worker ./cmd/worker

build-agent:
	$(GO) build -o $(BINARY_DIR)/vm-agent ./cmd/vm-agent

# Cross-compile vm-agent for Linux (to deploy inside VM)
build-agent-linux:
	GOOS=linux GOARCH=amd64 $(GO) build -o $(BINARY_DIR)/vm-agent-linux-amd64 ./cmd/vm-agent
	GOOS=linux GOARCH=arm64 $(GO) build -o $(BINARY_DIR)/vm-agent-linux-arm64 ./cmd/vm-agent

test:
	$(GO) test ./...

lint:
	$(GO) vet ./...

clean:
	rm -rf $(BINARY_DIR)

# Packer image build (requires packer installed)
# Usage: make build-image TEMPLATE=base
TEMPLATE ?= base
build-image:
	cd build/packer && packer build $(TEMPLATE).pkr.hcl
