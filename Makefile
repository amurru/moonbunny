.PHONY: build clean test lint fmt test-coverage test-race bench protogen help build-xiaotu build-cross build-platform e2e-certs e2e-build e2e e2e-down e2e-host

# Variables
BINARY_NAME=moonbunny
XIAOTU_NAME=xiaotu
BUILD_DIR=bin
CMD_DIR=cmd/moonbunny
XIAOTU_CMD_DIR=cmd/xiaotu
PROTO_DIR=proto
GO_FILES=$(shell find . -name '*.go' -not -path './vendor/*')

# Cross-compilation matrix (os/arch[/variant]).
# The optional variant sets GOARM (for arm) or GOMIPS (for the mips family).
PLATFORMS := linux/amd64 linux/arm64 linux/arm/7 linux/386 \
             windows/amd64 windows/386 \
             darwin/amd64 darwin/arm64 \
             linux/mips/softfloat linux/mipsle/softfloat

# Build targets
build:
	@echo "Building $(BINARY_NAME)..."
	@mkdir -p $(BUILD_DIR)
	go build -o $(BUILD_DIR)/$(BINARY_NAME) ./$(CMD_DIR)
	@echo "Build complete: $(BUILD_DIR)/$(BINARY_NAME)"

build-xiaotu:
	@echo "Building $(XIAOTU_NAME)..."
	@mkdir -p $(BUILD_DIR)
	go build -o $(BUILD_DIR)/$(XIAOTU_NAME) ./$(XIAOTU_CMD_DIR)
	@echo "Build complete: $(BUILD_DIR)/$(XIAOTU_NAME)"

build-all: build build-xiaotu

# Generate protobuf code for the implemented moonbunny services.
protogen:
	@echo "Generating protobuf code..."
	@protoc --go_out=. --go_opt=paths=source_relative \
	    --go-grpc_out=. --go-grpc_opt=paths=source_relative \
	    $(PROTO_DIR)/moonbunny.proto
	@echo "Protobuf code generation complete"

# Generate the Lua VM management services. These live in proto/lua/ with their
# own package (shodow/moonbunny/proto/lua) and are NOT registered on the server
# yet (no backing implementation). Run this only when adding implementations.
protogen-lua:
	@echo "Generating Lua protobuf code..."
	@protoc --go_out=. --go_opt=paths=source_relative \
	    --go-grpc_out=. --go-grpc_opt=paths=source_relative \
	    $(PROTO_DIR)/lua/lua.proto
	@echo "Lua protobuf code generation complete"

# Clean build artifacts
clean:
	@echo "Cleaning build artifacts..."
	@rm -rf $(BUILD_DIR)
	@rm -f coverage.out
	@echo "Clean complete"

# Run all tests
test:
	@echo "Running tests..."
	go test -v ./...

# Run tests with coverage
test-coverage:
	@echo "Running tests with coverage..."
	go test -coverprofile=coverage.out ./...
	go tool cover -html=coverage.out
	@echo "Coverage report generated: coverage.out"

# Run tests with race detector
test-race:
	@echo "Running tests with race detector..."
	go test -race -v ./...

# Run benchmarks
bench:
	@echo "Running benchmarks..."
	go test -bench=. -benchmem ./...

# Run linters
lint:
	@echo "Running linters..."
	@golangci-lint run ./... || echo "Note: golangci-lint not installed, skipping..."

# Format code
fmt:
	@echo "Formatting code..."
	@gofmt -s -w .
	@goimports -w . 2>/dev/null || echo "Note: goimports not installed, skipping..."

# Run go vet
vet:
	@echo "Running go vet..."
	go vet ./...

# Run staticcheck
staticcheck:
	@echo "Running staticcheck..."
	@staticcheck ./... || echo "Note: staticcheck not installed, skipping..."

# Download dependencies
deps:
	@echo "Downloading dependencies..."
	go mod download

# Tidy dependencies
mod-tidy:
	@echo "Tidying dependencies..."
	go mod tidy

# Verify dependencies
mod-verify:
	@echo "Verifying dependencies..."
	go mod verify

# Run application
run:
	@echo "Running $(BINARY_NAME)..."
	go run ./$(CMD_DIR)

# Generate SSL certificates
gen-cert:
	@echo "Generating SSL certificates..."
	go run ./$(CMD_DIR) -gen-cert

E2E_COMPOSE := docker compose -f e2e/docker-compose.e2e.yml

e2e-certs:
	@echo "Generating e2e certificates..."
	@go run ./e2e/gen-certs

e2e-build: e2e-certs
	@echo "Building e2e images..."
	@$(E2E_COMPOSE) build

e2e: e2e-build
	@echo "Running e2e suite..."
	@status=0; $(E2E_COMPOSE) run --rm tester || status=$$?; \
		 $(E2E_COMPOSE) down -v >/dev/null 2>&1; \
		 exit $$status

e2e-down:
	@$(E2E_COMPOSE) down -v

e2e-host: e2e-certs
	@echo "Running e2e tests on host against published ports..."
	@$(E2E_COMPOSE) up -d moonbunny collector
	@MB_GRPC_ADDR=localhost:50051 MB_MCP_ADDR=localhost:50052 MB_COLLECTOR_URL=http://localhost:8080 \
		 MB_CLIENT_CERT=$$(pwd)/e2e/certs/client.crt \
		 MB_CLIENT_KEY=$$(pwd)/e2e/certs/client.key \
		 MB_CA_CERT=$$(pwd)/e2e/certs/ca.crt \
		 MB_ROGUE_CLIENT_CERT=$$(pwd)/e2e/certs/rogue-client.crt \
		 MB_ROGUE_CLIENT_KEY=$$(pwd)/e2e/certs/rogue-client.key \
		 go test -tags=e2e -v ./test/e2e; status=$$?; \
		 $(E2E_COMPOSE) down -v >/dev/null 2>&1; exit $$status

# Development build
dev:
	@echo "Running in development mode..."
	go run ./$(CMD_DIR)

# Production build
prod:
	@echo "Building for production..."
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags="-s -w" -o $(BUILD_DIR)/$(BINARY_NAME)-linux-amd64 ./$(CMD_DIR)

# Cross-compile moonbunny for every platform in PLATFORMS.
# Output: bin/moonbunny-<os>-<arch>[.exe] (static, stripped).
build-cross:
	@mkdir -p $(BUILD_DIR)
	@for platform in $(PLATFORMS); do \
		os=$$(echo $$platform | cut -d/ -f1); \
		arch=$$(echo $$platform | cut -d/ -f2); \
		variant=$$(echo $$platform | cut -d/ -f3); \
		ext=""; if [ $$os = windows ]; then ext=".exe"; fi; \
		export GOOS=$$os GOARCH=$$arch CGO_ENABLED=0; \
		if [ -n "$$variant" ]; then \
			case $$arch in \
				arm) export GOARM=$$variant ;; \
				mips|mipsle|mips64|mips64le) export GOMIPS=$$variant ;; \
			esac; \
		fi; \
		out="$(BUILD_DIR)/$(BINARY_NAME)-$$os-$$arch$$ext"; \
		echo "Building $$out ..."; \
		go build -ldflags="-s -w" -o $$out ./$(CMD_DIR) || exit 1; \
	done
	@echo "Cross-build complete. Artifacts in $(BUILD_DIR)/"

# Build moonbunny for a single target.
# Usage: make build-platform GOOS=linux GOARCH=arm64 [GOARM=7] [GOMIPS=softfloat]
build-platform:
	@test -n "$(GOOS)" && test -n "$(GOARCH)" || { echo "Usage: make build-platform GOOS=<os> GOARCH=<arch> [GOARM=<7|6|5>] [GOMIPS=<softfloat|hardfloat>]"; exit 1; }
	@mkdir -p $(BUILD_DIR)
	@ext=""; if [ $(GOOS) = windows ]; then ext=".exe"; fi; \
		out="$(BUILD_DIR)/$(BINARY_NAME)-$(GOOS)-$(GOARCH)$$ext"; \
		echo "Building $$out ..."; \
		CGO_ENABLED=0 GOOS=$(GOOS) GOARCH=$(GOARCH) \
			$(if $(GOARM),GOARM=$(GOARM)) $(if $(GOMIPS),GOMIPS=$(GOMIPS)) \
			go build -ldflags="-s -w" -o $$out ./$(CMD_DIR) && \
		echo "Build complete: $$out"

# Install tools
install-tools:
	@echo "Installing development tools..."
	@go install github.com/golangci/golangci-lint/cmd/golangci-lint@latest
	@go install golang.org/x/tools/cmd/goimports@latest
	@go install honnef.co/go/tools/cmd/staticcheck@latest

# Help target
help:
	@echo "Moonbunny - Makefile targets"
	@echo ""
	@echo "Build:"
	@echo "  make build          - Build the moonbunny binary"
	@echo "  make build-xiaotu   - Build the xiaotu tool"
	@echo "  make build-all      - Build both binaries"
	@echo "  make protogen       - Generate protobuf code"
	@echo "  make clean          - Clean build artifacts"
	@echo "  make dev            - Run in development mode"
	@echo "  make prod           - Build for production"
	@echo "  make build-cross    - Cross-compile moonbunny for all platforms"
	@echo "  make build-platform - Cross-compile one target (GOOS=x GOARCH=y)"
	@echo ""
	@echo "Test:"
	@echo "  make test           - Run all tests"
	@echo "  make test-coverage  - Run tests with coverage"
	@echo "  make test-race     - Run tests with race detector"
	@echo "  make bench          - Run benchmarks"
	@echo ""
	@echo "Lint:"
	@echo "  make lint           - Run linters"
	@echo "  make fmt            - Format code"
	@echo "  make vet            - Run go vet"
	@echo "  make staticcheck    - Run staticcheck"
	@echo ""
	@echo "Dependencies:"
	@echo "  make deps           - Download dependencies"
	@echo "  make mod-tidy      - Tidy dependencies"
	@echo "  make mod-verify     - Verify dependencies"
	@echo "  make install-tools  - Install development tools"
	@echo ""
	@echo "Run:"
	@echo "  make run            - Run the application"
	@echo "  make gen-cert       - Generate SSL certificates"