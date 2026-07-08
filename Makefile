.PHONY: build clean test lint fmt test-coverage test-race bench protogen help build-xiaotu

# Variables
BINARY_NAME=moonbunny
XIAOTU_NAME=xiaotu
BUILD_DIR=bin
CMD_DIR=cmd/moonbunny
XIAOTU_CMD_DIR=cmd/xiaotu
PROTO_DIR=proto
GO_FILES=$(shell find . -name '*.go' -not -path './vendor/*')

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

# Generate protobuf code.
# NOTE: only moonbunny.proto is generated today. lua.proto shares the same
# go_package ("shodow/moonbunny/proto") and also declares message ExecutionResult,
# which collides with moonbunny.proto's. Before generating lua.proto, give it its
# own go_package (e.g. shodow/moonbunny/proto/lua) or rename the duplicate message.
protogen:
	@echo "Generating protobuf code..."
	@protoc --go_out=. --go_opt=paths=source_relative \
	    --go-grpc_out=. --go-grpc_opt=paths=source_relative \
	    $(PROTO_DIR)/moonbunny.proto
	@echo "Protobuf code generation complete"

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

# Development build
dev:
	@echo "Running in development mode..."
	go run ./$(CMD_DIR)

# Production build
prod:
	@echo "Building for production..."
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags="-s -w" -o $(BUILD_DIR)/$(BINARY_NAME)-linux-amd64 ./$(CMD_DIR)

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