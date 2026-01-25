# Moonbunny - Agent Development Guide

This document provides build/lint/test commands and code style guidelines for AI agents working on moonbunny codebase.

## Build, Lint, and Test Commands

### Building

```bash
go build -o bin/moonbunny ./cmd/moonbunny
make protogen
protoc --go_out=. --go_opt=paths=source_relative \
    --go-grpc_out=. --go-grpc_opt=paths=source_relative \
    proto/moonbunny.proto proto/lua.proto
go clean
```

### Linting

```bash
make lint
golangci-lint run ./...
make fmt
gofmt -s -w .
goimports -w .
go vet ./...
staticcheck ./...
```

### Testing

```bash
make test
go test -v ./...
make test-coverage
go test -coverprofile=coverage.out ./...
go tool cover -html=coverage.out
go test -v -run TestSpecificFunction ./pkg/lua
go test -v ./pkg/lua
go test -race ./...
make bench
go test -bench=. -benchmem ./...
```

### Development

```bash
go mod download && go mod tidy
go get -u ./... && go mod tidy
go mod verify
go run ./cmd/moonbunny
go run ./cmd/moonbunny -config config/config.yaml
go run ./cmd/moonbunny -gen-cert
```

## Code Style Guidelines

For detailed guidelines, see: [CODE_STYLE.md](CODE_STYLE.md) | [TESTING.md](TESTING.md) | [SECURITY.md](SECURITY.md) | [API_GUIDE.md](API_GUIDE.md)

### Key Patterns

```go
// Import: stdlib → third-party → local
import (
    "context" "github.com/yuin/gopher-lua" "shodow/moonbunny/pkg/lua")

// Struct receivers use pointers
func (e *LuaEngine) LoadScript(path string) (*ScriptInfo, error)

// Error wrapping
return nil, fmt.Errorf("failed: %w", err)

// Context for timeout
ctx, cancel := context.WithTimeout(context.Background(), timeout)
defer cancel()

// Mutex for shared state
type LuaEngine struct { mu sync.RWMutex; L *lua.LState }

// gRPC validation
if err := s.authMgr.ValidateContext(ctx); err != nil {
    return nil, status.Errorf(codes.Unauthenticated, "failed")
}

// Lua function signature
func getEnv(L *lua.LState) int {
    value := os.Getenv(L.CheckString(1))
    L.Push(lua.LString(value))
    return 1
}
```

### Quick Reference

- **No comments** (unless requested)
- **Idiomatic Go** (see [CODE_STYLE.md#general-principles](CODE_STYLE.md#general-principles))
- **Error handling**: Always handle, wrap with context (see [CODE_STYLE.md#error-handling](CODE_STYLE.md#error-handling))
- **gRPC**: Validate context, use status codes (see [CODE_STYLE.md#grpc-service-implementation](CODE_STYLE.md#grpc-service-implementation))
- **Lua**: Check arg types, handle Lua errors (see [CODE_STYLE.md#lua-integration](CODE_STYLE.md#lua-integration))
- **Concurrency**: Use `sync.RWMutex`, avoid sharing Lua state (see [CODE_STYLE.md#concurrency](CODE_STYLE.md#concurrency))
- **Security**: Validate inputs, use sandbox (see [SECURITY.md](SECURITY.md))

### Testing

See [TESTING.md](TESTING.md) for complete testing strategies.

```go
// Table-driven tests
func TestLuaEngine_LoadScript(t *testing.T) {
    tests := []struct{ name string; path string; wantErr bool }{
        {"valid", "./testdata/valid.lua", false},
        {"invalid", "/nonexistent.lua", true},
    }
    for _, tt := range tests {
        t.Run(tt.name, func(t *testing.T) {
            engine := NewLuaEngine()
            got, err := engine.LoadScript(tt.path)
            if (err != nil) != tt.wantErr {
                t.Errorf("error = %v, wantErr %v", err, tt.wantErr)
            }
        })
    }
}
```

## Additional Reference

- [CODE_STYLE.md](CODE_STYLE.md) - Complete code style guidelines
- [TESTING.md](TESTING.md) - Testing strategies and patterns
- [SECURITY.md](SECURITY.md) - Security best practices
- [API_GUIDE.md](API_GUIDE.md) - gRPC and MCP API patterns