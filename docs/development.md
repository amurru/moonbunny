# Development

## Building

```bash
make build              # build moonbunny binary
make build-xiaotu       # build xiaotu config tool
make all                # build both
```

Binaries are written to `bin/`.

## Code Generation

After editing `.proto` files, regenerate the Go stubs:

```bash
make protogen           # proto/moonbunny.* (active services)
make protogen-lua       # proto/lua/lua.* (deferred services)
```

Or manually:

```bash
protoc --go_out=. --go_opt=paths=source_relative \
    --go-grpc_out=. --go-grpc_opt=paths=source_relative \
    proto/moonbunny.proto proto/lua.proto
```

Generated files are committed to the repository.

## Testing

### Unit Tests

```bash
make test               # go test ./...
make test-race          # with race detector
make test-coverage      # with coverage report
make bench              # benchmarks
```

### End-to-End Tests

The E2E suite brings up the server, a UDP telemetry collector, and a Go test
driver in Docker Compose. It exercises the real deployment topology -- embedded
config, mTLS, MCP, and the full-access Lua engine.

```bash
make e2e                # build images, run all E2E tests, tear down
make e2e-host           # run Go tests on the host against published ports
```

Requires Docker. Each run regenerates certificate fixtures under `e2e/certs/`
(gitignored).

## Linting

```bash
make lint               # run all linters
make vet                # go vet ./...
make fmt                # gofmt + goimports
golangci-lint run ./...
staticcheck ./...
```

## Project Structure

```
moonbunny/
├── cmd/
│   ├── moonbunny/          # Main application entrypoint
│   └── xiaotu/             # Configuration management tool
├── pkg/
│   ├── lua/                # Lua engine (full system access)
│   ├── grpc/               # gRPC service implementations
│   ├── mcp/                # MCP protocol implementation
│   ├── auth/               # Authentication (mTLS)
│   ├── jobs/               # Job scheduling
│   ├── config/             # Embedded binary configuration
│   └── remote/             # Remote UDP logging
├── proto/                  # Protocol definitions
├── scripts/                # Lua scripts
├── certs/                  # Certificates
├── e2e/                    # End-to-end tests
└── docs/                   # Documentation
```

## Code Style

### Conventions

- **No comments on code** (unless requested)
- **Idiomatic Go** -- follow standard Go patterns
- **Error handling** -- always handle errors, wrap with context
- **Struct receivers** -- use pointers (`func (e *LuaEngine) LoadScript(...)`)
- **Imports** -- stdlib -> third-party -> local

### Concurrency

- Use `sync.RWMutex` for shared state
- Avoid sharing Lua state across goroutines
- Lua engine uses `sync.RWMutex` for thread-safe access

### Key Patterns

```go
// Context for timeout
ctx, cancel := context.WithTimeout(context.Background(), timeout)
defer cancel()

// Error wrapping
if err != nil {
    return nil, fmt.Errorf("failed to load script %q: %w", path, err)
}

// gRPC validation
if err := s.authMgr.ValidateContext(ctx); err != nil {
    return nil, status.Errorf(codes.Unauthenticated, "auth required")
}

// Thread-safe Lua access
type LuaEngine struct {
    mu sync.RWMutex
    L  *lua.LState
}
```

## Remote Deployment Workflow

```bash
# 1. Build
make build

# 2. Configure
./bin/xiaotu set grpc.port 50051
./bin/xiaotu set mcp.port 50052
./bin/xiaotu set logging.remote_endpoint udp://admin.example.com:5140

# 3. Validate and pack
./bin/xiaotu validate
./bin/xiaotu pack ./bin/moonbunny

# 4. Deploy single binary
scp ./bin/moonbunny user@remote-server:/usr/local/bin/
ssh user@remote-server "moonbunny"
```

## Additional Resources

- [Architecture Overview](architecture.md)
- [Security Guide](security.md)
- [Internal Architecture Docs](internal/01-architecture-overview.md)
