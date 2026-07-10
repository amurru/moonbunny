# Moonbunny - just command runner
# Run `just --list` to see all available recipes.

# ── Variables ──────────────────────────────────────────────────────────────────
binary_name := "moonbunny"
xiaotu_name := "xiaotu"
build_dir := "bin"
cmd_dir := "cmd/moonbunny"
xiaotu_cmd_dir := "cmd/xiaotu"
proto_dir := "proto"
mkdocs := "/tmp/mkdocs-venv/bin/python -m mkdocs"
e2e_compose := "docker compose -f e2e/docker-compose.e2e.yml"

# ── Docs ───────────────────────────────────────────────────────────────────────

# Serve documentation locally (http://127.0.0.1:8000)
serve-docs:
    {{mkdocs}} serve

# Build documentation site to site/
build-docs:
    {{mkdocs}} build --strict

# ── Build ──────────────────────────────────────────────────────────────────────

# Build the moonbunny binary
build:
    mkdir -p {{build_dir}}
    go build -o {{build_dir}}/{{binary_name}} ./{{cmd_dir}}

# Build the xiaotu config tool
build-xiaotu:
    mkdir -p {{build_dir}}
    go build -o {{build_dir}}/{{xiaotu_name}} ./{{xiaotu_cmd_dir}}

# Build both binaries
build-all: build build-xiaotu

# Build for production (static linked, stripped)
prod:
    CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags="-s -w" \
        -o {{build_dir}}/{{binary_name}}-linux-amd64 ./{{cmd_dir}}

# Run the application in development mode
run:
    go run ./{{cmd_dir}}

# ── Proto ──────────────────────────────────────────────────────────────────────

# Regenerate protobuf stubs
protogen:
    protoc --go_out=. --go_opt=paths=source_relative \
        --go-grpc_out=. --go-grpc_opt=paths=source_relative \
        {{proto_dir}}/moonbunny.proto

# Regenerate Lua protobuf stubs (deferred services)
protogen-lua:
    protoc --go_out=. --go_opt=paths=source_relative \
        --go-grpc_out=. --go-grpc_opt=paths=source_relative \
        {{proto_dir}}/lua/lua.proto

# ── Test ───────────────────────────────────────────────────────────────────────

# Run all tests
test:
    go test -v ./...

# Run tests with coverage
test-coverage:
    go test -coverprofile=coverage.out ./...
    go tool cover -html=coverage.out

# Run tests with race detector
test-race:
    go test -race -v ./...

# Run benchmarks
bench:
    go test -bench=. -benchmem ./...

# ── Lint ───────────────────────────────────────────────────────────────────────

# Run linters (golangci-lint)
lint:
    golangci-lint run ./...

# Format code (gofmt + goimports)
fmt:
    gofmt -s -w .
    -goimports -w .

# Run go vet
vet:
    go vet ./...

# Run staticcheck
staticcheck:
    staticcheck ./...

# ── E2E ────────────────────────────────────────────────────────────────────────

# Run the full E2E suite (Docker Compose)
e2e: e2e-certs
    {{e2e_compose}} build
    @status=0; {{e2e_compose}} run --rm tester || status=$$?; \
        {{e2e_compose}} down -v >/dev/null 2>&1; \
        exit $$status

# Run E2E tests on the host against published ports
e2e-host: e2e-certs
    {{e2e_compose}} up -d moonbunny collector
    @MB_GRPC_ADDR=localhost:50051 MB_MCP_ADDR=localhost:50052 \
        MB_COLLECTOR_URL=http://localhost:8080 \
        MB_CLIENT_CERT=$(pwd)/e2e/certs/client.crt \
        MB_CLIENT_KEY=$(pwd)/e2e/certs/client.key \
        MB_CA_CERT=$(pwd)/e2e/certs/ca.crt \
        MB_ROGUE_CLIENT_CERT=$(pwd)/e2e/certs/rogue-client.crt \
        MB_ROGUE_CLIENT_KEY=$(pwd)/e2e/certs/rogue-client.key \
        go test -tags=e2e -v ./test/e2e; status=$$?; \
        {{e2e_compose}} down -v >/dev/null 2>&1; exit $$status

# Generate E2E test certificates
e2e-certs:
    go run ./e2e/gen-certs

# Tear down E2E containers
e2e-down:
    {{e2e_compose}} down -v

# ── Housekeeping ───────────────────────────────────────────────────────────────

# Clean build artifacts
clean:
    rm -rf {{build_dir}}
    rm -f coverage.out

# Generate mTLS certificates
gen-cert:
    go run ./{{cmd_dir}} -gen-cert

# Download dependencies
deps:
    go mod download

# Tidy dependencies
mod-tidy:
    go mod tidy

# Verify dependencies
mod-verify:
    go mod verify

# Install development tools
install-tools:
    go install github.com/golangci/golangci-lint/cmd/golangci-lint@latest
    go install golang.org/x/tools/cmd/goimports@latest
    go install honnef.co/go/tools/cmd/staticcheck@latest

# ── Quick check ────────────────────────────────────────────────────────────────

# Run the full check suite: vet + lint + test
check: vet lint test

# ── Default ────────────────────────────────────────────────────────────────────

# Show available recipes
default:
    @just --list
