# Moonbunny Code Style Guidelines

This document provides detailed code style guidelines for moonbunny development.

## General Principles

- **No comments**: Add comments only when requested by user
- **Idiomatic Go**: Follow Go best practices and conventions
- **Performance-First**: Prioritize performance for gRPC and Lua operations
- **Security-Minded**: Always consider security implications (full Lua access)
- **Minimal Dependencies**: Only use necessary dependencies
- **Context Awareness**: Use Go context for cancellation and timeouts
- **Embedded Configuration**: Use xiaotu tool for config management

## Import Organization

```go
// Standard library first, third-party libraries, local packages
import (
    "context"
    "fmt"
    "time"

    "github.com/yuin/gopher-lua"
    "google.golang.org/grpc"
    "google.golang.org/grpc/codes"

    "shodow/moonbunny/pkg/lua"
    "shodow/moonbunny/pkg/grpc/pb"
)
```

- Group imports: stdlib, third-party, local
- Use blank lines between groups
- Sort alphabetically within groups
- Avoid unused imports

## Formatting and Types

```go
// Use meaningful variable names
func (e *LuaEngine) LoadScript(path string) (*ScriptInfo, error) {
    script, err := e.parseScript(path)
    if err != nil {
        return nil, fmt.Errorf("failed to parse script: %w", err)
    }
    return script, nil
}

// Use struct pointers for complex types
type LuaEngine struct {
    L            *lua.LState
    mu           sync.RWMutex
    registry     *ScriptRegistry
}

// Use value types for simple data
type ScriptInfo struct {
    Name    string
    Version string
}
```

- Use `gofmt` for formatting (no tabs, spaces for indentation)
- Exported types/functions: PascalCase
- Unexported types/functions: camelCase
- Use struct receivers: `func (e *Engine)` not `func (e Engine)`
- Prefer pointers for structs that may be modified or are large

## Naming Conventions

```go
// Packages: lowercase, single word, no underscores
package lua      // NOT: lua_engine, luaEngine

// Constants: PascalCase or SCREAMING_SNAKE_CASE
const MaxMemoryMB = 512
const DEFAULT_TIMEOUT = 30 * time.Second

// Interfaces: simple, descriptive names
type ScriptLoader interface {
    Load(path string) (*Script, error)
    Unload(name string) error
}

// Error variables: Err prefix
var ErrScriptNotFound = errors.New("script not found")
var ErrExecutionTimeout = errors.New("execution timeout")
```

## Error Handling

```go
// Always handle errors
if err := L.DoFile(path); err != nil {
    return fmt.Errorf("failed to load script %s: %w", path, err)
}

// Use errors.Is and errors.As for error checking
if errors.Is(err, ErrScriptNotFound) {
    return nil, status.Error(codes.NotFound, "script not found")
}

// Wrap errors with context
return nil, fmt.Errorf("failed to execute Lua code: %w", err)

// Log errors before returning
logger.Error("script execution failed",
    zap.String("script", name),
    zap.Error(err),
)
```

- Never ignore errors
- Use `fmt.Errorf` with `%w` to wrap errors
- Use `errors.Is` and `errors.As` for error inspection
- Return early on errors to reduce nesting
- Include context in error messages

## gRPC Service Implementation

```go
// Use context from request
func (s *Server) LoadScript(ctx context.Context, req *pb.LoadScriptRequest) (*pb.LoadScriptResponse, error) {
    // Validate context first
    if err := s.authMgr.ValidateContext(ctx); err != nil {
        return nil, status.Errorf(codes.Unauthenticated, "authentication failed")
    }

    // Validate request
    if req.Path == "" {
        return nil, status.Error(codes.InvalidArgument, "path is required")
    }

    // Execute logic
    script, err := s.luaEngine.LoadScript(req.Path)
    if err != nil {
        return nil, status.Errorf(codes.Internal, "failed to load script: %v", err)
    }

    return &pb.LoadScriptResponse{
        Script:   script,
        Success:   true,
    }, nil
}
```

- Always validate context
- Validate request parameters
- Use appropriate gRPC status codes
- Return protobuf messages, not Go types
- Use interceptors for cross-cutting concerns

## Lua Integration

```go
// Register Go functions to Lua
func (e *LuaEngine) RegisterSystemModule() {
    mod := L.SetFuncs(L.NewTable(), map[string]lua.LGFunction{
        "get_env":        getEnv,
        "set_env":        setEnv,
        "execute":         executeCommand,
        "remove_file":     removeFile,
        "rename_file":     renameFile,
    })
    L.SetField(mod, "version", lua.LString("1.0.0"))
    L.SetGlobal("system", mod)
}

// Lua function signature (full system access)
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

// Remove file (full system access)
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

// Execute Lua code
if err := L.DoString(code); err != nil {
    if luaErr, ok := err.(*lua.ApiError); ok {
        return nil, fmt.Errorf("Lua error at %s: %v", luaErr.Where(), luaErr)
    }
    return nil, err
}
```

- Always check argument types with `CheckString`, `CheckInt`, etc.
- Push results to stack with `Push`
- Return number of results pushed
- Use `PCall` for protected calls
- Handle Lua-specific errors
- **WARNING**: Full system access - no sandbox restrictions

## Concurrency

```go
// Use mutex to protect shared state
type LuaEngine struct {
    mu sync.RWMutex
    L  *lua.LState
}

// Read operations: use RLock
func (e *LuaEngine) GetScript(name string) (*Script, bool) {
    e.mu.RLock()
    defer e.mu.RUnlock()
    script, ok := e.scripts[name]
    return script, ok
}

// Write operations: use Lock
func (e *LuaEngine) LoadScript(path string) (*Script, error) {
    e.mu.Lock()
    defer e.mu.Unlock()
    // Load and register script
}
```

- Use `sync.RWMutex` for read-heavy data structures
- Always defer `Unlock()` after `Lock()`
- Use channels for communication between goroutines
- Use `context` for cancellation
- Avoid sharing Lua state between goroutines

## Testing

### Table-Driven Tests

```go
func TestLuaEngine_LoadScript(t *testing.T) {
    tests := []struct {
        name    string
        path    string
        want    *Script
        wantErr bool
    }{
        {
            name:    "valid script",
            path:    "./testdata/valid.lua",
            wantErr: false,
        },
        {
            name:    "invalid path",
            path:    "/nonexistent.lua",
            wantErr: true,
        },
    }

    for _, tt := range tests {
        t.Run(tt.name, func(t *testing.T) {
            engine := NewLuaEngine()
            got, err := engine.LoadScript(tt.path)
            if (err != nil) != tt.wantErr {
                t.Errorf("LoadScript() error = %v, wantErr %v", err, tt.wantErr)
                return
            }
        })
    }
}
```

### Testing Guidelines

- Use table-driven tests for multiple cases
- Test both success and failure paths
- Use `t.Run` for subtests
- Use `testify` for assertions if needed
- Mock external dependencies
- Test concurrency with `go test -race`

## Configuration

```go
// Use struct tags for YAML/JSON
type Config struct {
    Server    ServerConfig    `yaml:"server"`
    GRPC      GRPCConfig      `yaml:"grpc"`
    Lua       LuaConfig       `yaml:"lua"`
}

// Provide defaults
func DefaultConfig() *Config {
    return &Config{
        GRPC: GRPCConfig{
            Port: 50051,
            Host: "0.0.0.0",
        },
    }
}
```

- Use `yaml` tags for configuration
- Provide sensible defaults
- Validate configuration on load
- Document all configuration options

### Embedded Binary Configuration

```go
// Read embedded config from binary EOF
func ReadEmbeddedConfig(binaryPath string) (*Config, error) {
    file, err := os.Open(binaryPath)
    if err != nil {
        return nil, err
    }
    defer file.Close()

    const configSize = 523
    info, err := file.Stat()
    if err != nil {
        return nil, err
    }

    offset := info.Size() - int64(configSize)
    if offset < 0 {
        return nil, fmt.Errorf("binary too small for embedded config")
    }

    _, err = file.Seek(offset, 0)
    if err != nil {
        return nil, err
    }

    buf := make([]byte, configSize)
    if _, err := io.ReadFull(file, buf); err != nil {
        return nil, err
    }

    return ParseMBXC(buf)
}

// Write embedded config to binary
func WriteEmbeddedConfig(binaryPath string, config *Config) error {
    data, err := PackMBXC(config)
    if err != nil {
        return err
    }

    file, err := os.OpenFile(binaryPath, os.O_APPEND|os.O_WRONLY, 0644)
    if err != nil {
        return err
    }
    defer file.Close()

    _, err = file.Write(data)
    return err
}
```

- Read last 523 bytes from binary EOF
- Validate MBXC magic header ("MBXC")
- Verify CRC32 checksum
- Append-only (never modify executable section)

## Logging

```go
// Use structured logging
logger.Info("script loaded",
    zap.String("name", script.Name),
    zap.String("path", script.Path),
    zap.Duration("duration", duration),
)

logger.Error("script execution failed",
    zap.String("script", name),
    zap.Error(err),
    zap.String("execution_id", execID),
)
```

- Use structured logging (zap is recommended)
- Include context in log messages
- Log at appropriate levels (debug, info, error)
- Avoid logging sensitive information

### Remote UDP Logging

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

- Use UDP for fire-and-forget logging
- Small buffer (100 entries, ~15-20KB RAM)
- Silent drop on failures (never block application)
- Compact JSON format for efficient transmission

## Security Considerations

```go
// Validate all inputs
func (e *LuaEngine) LoadScript(path string) (*Script, error) {
    // Sanitize path
    cleanPath := filepath.Clean(path)
    if filepath.IsAbs(cleanPath) {
        return nil, fmt.Errorf("absolute paths not allowed")
    }

    // Check path is within allowed directory
    if !strings.HasPrefix(cleanPath, e.config.ScriptDir) {
        return nil, fmt.Errorf("path outside allowed directory")
    }
}

// Use context for timeout
ctx, cancel := context.WithTimeout(context.Background(), timeout)
defer cancel()
L.SetContext(ctx)
```

- Always validate and sanitize inputs
- **WARNING**: No Lua sandbox - full system access enabled
- Set timeouts for all operations
- Never expose internal state through logs
- Validate certificates for mTLS
- Only load trusted Lua scripts

## Performance Guidelines

- Use `sync.Pool` for frequently allocated objects
- Avoid unnecessary allocations in hot paths
- Use streaming for large responses
- Cache frequently accessed data
- Profile with `pprof` before optimization
- Use benchmarks to verify improvements

## MCP Integration

```go
// Convert Lua functions to MCP tools
func (b *LuaMCPBridge) ScanLuaFunctions() []Tool {
    tools := make([]Tool, 0)
    // Scan Lua global namespace for functions
    L.ForEach(L.GetGlobal("_G"), func(key LValue, val LValue) {
        if fn, ok := val.(*LFunction); ok {
            tool := Tool{
                Name:        L.CheckString(1),
                Description: "Lua function",
                Handler:     func(ctx context.Context, params map[string]interface{}) (interface{}, error) {
                    return b.CallLuaFunction(fn, params)
                },
            }
            tools = append(tools, tool)
        }
    })
    return tools
}
```

- Automatically discover Lua functions as tools
- Provide JSON Schema for tool inputs
- Handle Lua errors gracefully
- Use structured data for tool responses
- Implement proper SSE streaming

## Documentation

- Keep README.md up to date
- Document API endpoints with examples
- Add usage examples in code
- Comment complex algorithms when necessary
- Maintain CHANGELOG.md for releases