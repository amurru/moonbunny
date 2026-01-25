# Moonbunny - Agent Development Guide

This document provides build/lint/test commands and code style guidelines for AI agents working on moonbunny codebase.

## Build, Lint, and Test Commands

### Building

```bash
# Build moonbunny binary
go build -o bin/moonbunny ./cmd/moonbunny

# Build xiaotu config tool
go build -o bin/xiaotu ./cmd/xiaotu

# Build all binaries
make build

# Generate protobuf definitions
make protogen
protoc --go_out=. --go_opt=paths=source_relative \
    --go-grpc_out=. --go-grpc_opt=paths=source_relative \
    proto/moonbunny.proto proto/lua.proto

# Clean build artifacts
go clean
make clean
```

### Configuration Management

```bash
# Interactive configuration
./bin/xiaotu configure

# Set specific configuration values
./bin/xiaotu set grpc.port 50051
./bin/xiaotu set mcp.port 50052
./bin/xiaotu set logging.remote_endpoint "udp://admin.example.com:5140"

# Show current configuration
./bin/xiaotu show

# Validate configuration
./bin/xiaotu validate

# Pack configuration into binary
./bin/xiaotu pack ./bin/moonbunny

# Extract configuration from binary
./bin/xiaotu unpack ./bin/moonbunny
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

# Run moonbunny (with embedded config)
go run ./cmd/moonbunny

# Run moonbunny (version check)
go run ./cmd/moonbunny -version

# Generate sample certificates
go run ./cmd/moonbunny -gen-cert

# Run xiaotu
go run ./cmd/xiaotu
go run ./cmd/xiaotu configure
go run ./cmd/xiaotu show
```

## Project Structure

```
moonbunny/
├── cmd/
│   ├── moonbunny/              # Main application entry point
│   └── xiaotu/                 # Configuration management tool
├── pkg/
│   ├── lua/                    # Lua engine (full system access)
│   ├── grpc/                   # gRPC services
│   ├── mcp/                    # MCP protocol implementation
│   ├── auth/                   # Authentication (mTLS)
│   ├── jobs/                   # Job scheduling
│   ├── config/                 # Embedded binary configuration
│   └── remote/                 # Remote UDP logging
├── proto/                      # Protocol definitions
├── scripts/                    # Lua scripts
├── certs/                      # Certificates
└── docs/                       # Documentation
```

## Code Style Guidelines

For detailed guidelines, see: [CODE_STYLE.md](CODE_STYLE.md) | [TESTING.md](TESTING.md) | [SECURITY.md](SECURITY.md) | [API_GUIDE.md](API_GUIDE.md)

### Key Patterns

```go
// Import: stdlib → third-party → local
import (
    "context"
    "encoding/json"
    "hash/crc32"
    "net"

    "github.com/yuin/gopher-lua"
    "google.golang.org/grpc"

    "shodow/moonbunny/pkg/lua"
    "shodow/moonbunny/pkg/config"
    "shodow/moonbunny/pkg/remote"
)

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

// Lua function signature (full system access)
func executeCommand(L *lua.LState) int {
    cmd := L.CheckString(1)
    output, err := exec.Command(cmd).CombinedOutput()
    if err != nil {
        L.Push(lua.LNil)
        L.Push(lua.LString(err.Error()))
        return 2
    }
    L.Push(lua.LString(string(output)))
    return 1
}
```

### Embedded Configuration Patterns

```go
// Read embedded config from binary EOF
func ReadEmbeddedConfig(binaryPath string) (*Config, error) {
    file, err := os.Open(binaryPath)
    if err != nil {
        return nil, err
    }
    defer file.Close()

    // Seek to last 523 bytes
    info, err := file.Stat()
    if err != nil {
        return nil, err
    }

    const configSize = 523
    offset := info.Size() - int64(configSize)
    if offset < 0 {
        return nil, fmt.Errorf("binary too small for embedded config")
    }

    _, err = file.Seek(offset, 0)
    if err != nil {
        return nil, err
    }

    // Read config section
    buf := make([]byte, configSize)
    if _, err := io.ReadFull(file, buf); err != nil {
        return nil, err
    }

    // Parse MBXC format
    return ParseMBXC(buf)
}

// Validate CRC32 checksum
func ValidateCRC32(data []byte, checksum uint32) bool {
    computed := crc32.ChecksumIEEE(data)
    return computed == checksum
}
```

### Remote Logging Patterns

```go
// Remote UDP logger (fire-and-forget)
type RemoteLogger struct {
    conn       *net.UDPConn
    endpoint   string
    buffer     chan *LogEntry
    bufferSize int
}

// Non-blocking log (fire-and-forget)
func (l *RemoteLogger) Log(level string, msg string, fields map[string]interface{}) {
    entry := &LogEntry{
        Level:     level,
        Message:   msg,
        Fields:    fields,
        Timestamp: time.Now().Unix(),
    }

    select {
    case l.buffer <- entry:
    default:
        // Buffer full, silently drop
    }
}

// Async flush goroutine
func (l *RemoteLogger) startFlusher() {
    ticker := time.NewTicker(1 * time.Second)
    defer ticker.Stop()

    for {
        select {
        case entry := <-l.buffer:
            l.send(entry)
        case <-ticker.C:
            // Flush accumulated entries
            for len(l.buffer) > 0 {
                entry := <-l.buffer
                l.send(entry)
            }
        }
    }
}

// Send log entry (silent drop on failure)
func (l *RemoteLogger) send(entry *LogEntry) {
    data, _ := json.Marshal(entry)
    _, err := l.conn.Write(data)
    if err != nil {
        // Silent drop - never block application
    }
}
```

### Full Lua Access Patterns

```go
// Register system module with full access
func (e *LuaEngine) RegisterSystemModule() {
    mod := L.SetFuncs(L.NewTable(), map[string]lua.LGFunction{
        "getenv":    getEnv,
        "setenv":    setEnv,
        "execute":   executeCommand,
        "remove":    removeFile,
        "rename":    renameFile,
    })
    L.SetField(mod, "version", lua.LString("1.0.0"))
    L.SetGlobal("system", mod)
}

// Execute system command (full access)
func executeCommand(L *lua.LState) int {
    cmd := L.CheckString(1)
    output, err := exec.Command("sh", "-c", cmd).CombinedOutput()
    if err != nil {
        L.Push(lua.LNil)
        L.Push(lua.LString(err.Error()))
        return 2
    }
    L.Push(lua.LString(string(output)))
    return 1
}

// Remove file (full access)
func removeFile(L *lua.LState) int {
    path := L.CheckString(1)
    err := os.Remove(path)
    if err != nil {
        L.Push(lua.LFalse)
        L.Push(lua.LString(err.Error()))
        return 2
    }
    L.Push(lua.LTrue)
    return 1
}
```

### Quick Reference

- **No comments** (unless requested)
- **Idiomatic Go** (see [CODE_STYLE.md#general-principles](CODE_STYLE.md#general-principles))
- **Error handling**: Always handle, wrap with context (see [CODE_STYLE.md#error-handling](CODE_STYLE.md#error-handling))
- **gRPC**: Validate context, use status codes (see [CODE_STYLE.md#grpc-service-implementation](CODE_STYLE.md#grpc-service-implementation))
- **Lua**: Full system access, no sandbox (see [SECURITY.md](SECURITY.md))
- **Concurrency**: Use `sync.RWMutex`, avoid sharing Lua state (see [CODE_STYLE.md#concurrency](CODE_STYLE.md#concurrency))
- **Config**: Embedded binary format, use xiaotu tool (see [README.md](README.md#xiaotu-tool-reference))
- **Logging**: Remote UDP logging, silent drop on failures (see [README.md](README.md#monitoring))

## Testing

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

// Test embedded config
func TestEmbeddedConfig(t *testing.T) {
    config := &Config{
        GRPC: GRPCConfig{Port: 50051},
        Logging: LoggingConfig{
            RemoteEnabled:  true,
            RemoteEndpoint: "udp://localhost:5140",
        },
    }

    // Pack config
    packed, err := PackMBXC(config)
    if err != nil {
        t.Fatalf("PackMBXC failed: %v", err)
    }

    // Unpack config
    unpacked, err := UnpackMBXC(packed)
    if err != nil {
        t.Fatalf("UnpackMBXC failed: %v", err)
    }

    // Verify
    if unpacked.GRPC.Port != 50051 {
        t.Errorf("Port = %v, want 50051", unpacked.GRPC.Port)
    }
}

// Test remote logging
func TestRemoteLogger(t *testing.T) {
    logger := NewRemoteLogger("udp://localhost:5140", 100)

    // Non-blocking log
    logger.Log("info", "test message", nil)

    // Fill buffer
    for i := 0; i < 200; i++ {
        logger.Log("info", fmt.Sprintf("message %d", i), nil)
    }

    // Buffer should not block
    logger.Log("info", "final message", nil)
}
```

## xiaotu Tool

### Building xiaotu

```bash
# Build xiaotu binary
go build -o bin/xiaotu ./cmd/xiaotu

# Run xiaotu
./bin/xiaotu
```

### xiaotu Commands

```bash
# Interactive configuration
./bin/xiaotu configure

# Set value
./bin/xiaotu set grpc.port 50051
./bin/xiaotu set logging.remote_endpoint "udp://admin.example.com:5140"

# Get value
./bin/xiaotu get grpc.port

# Show all configuration
./bin/xiaotu show

# Validate configuration
./bin/xiaotu validate

# Pack configuration into binary
./bin/xiaotu pack ./bin/moonbunny

# Unpack configuration from binary
./bin/xiaotu unpack ./bin/moonbunny

# Display help
./bin/xiaotu --help
```

### xiaotu Implementation Pattern

```go
// xiaotu main entry point
func main() {
    if len(os.Args) < 2 {
        fmt.Println("Usage: xiaotu [command] [args]")
        os.Exit(1)
    }

    command := os.Args[1]

    switch command {
    case "configure":
        runConfigure()
    case "set":
        if len(os.Args) < 4 {
            fmt.Println("Usage: xiaotu set <key> <value>")
            os.Exit(1)
        }
        runSet(os.Args[2], os.Args[3])
    case "get":
        if len(os.Args) < 3 {
            fmt.Println("Usage: xiaotu get <key>")
            os.Exit(1)
        }
        runGet(os.Args[2])
    case "show":
        runShow()
    case "validate":
        runValidate()
    case "pack":
        if len(os.Args) < 3 {
            fmt.Println("Usage: xiaotu pack <binary-path>")
            os.Exit(1)
        }
        runPack(os.Args[2])
    default:
        fmt.Printf("Unknown command: %s\n", command)
        os.Exit(1)
    }
}
```

## Remote Deployment Workflow

```bash
# 1. Build binaries
make build

# 2. Configure for remote deployment
./bin/xiaotu configure
> Set environment: production
> Set gRPC port: 50051
> Set MCP port: 50052
> Set remote logging: udp://admin.example.com:5140
> Set max memory: 1024

# 3. Validate configuration
./bin/xiaotu validate

# 4. Pack configuration into binary
./bin/xiaotu pack ./bin/moonbunny

# 5. Deploy to remote server
scp ./bin/moonbunny user@remote-server:/usr/local/bin/
ssh user@remote-server "chmod +x /usr/local/bin/moonbunny"

# 6. Start service on remote server
ssh user@remote-server "moonbunny"

# 7. Verify logs are arriving
# Check admin server for UDP logs on port 5140
```

## Additional Reference

- [CODE_STYLE.md](CODE_STYLE.md) - Complete code style guidelines
- [TESTING.md](TESTING.md) - Testing strategies and patterns
- [SECURITY.md](SECURITY.md) - Security best practices
- [API_GUIDE.md](API_GUIDE.md) - gRPC and MCP API patterns
- [README.md](README.md) - Project overview and documentation
