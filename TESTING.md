# Moonbunny Testing Guide

This document provides testing strategies and patterns for moonbunny development.

## Testing Command Reference

Run all tests:
```bash
make test
go test -v ./...
```

Run a single test:
```bash
go test -v -run TestSpecificFunction ./pkg/lua
```

Run tests in a specific package:
```bash
go test -v ./pkg/lua
```

Run tests with race detection:
```bash
go test -race ./...
```

Run tests with coverage:
```bash
make test-coverage
go test -coverprofile=coverage.out ./...
go tool cover -html=coverage.out
```

Run benchmarks:
```bash
make bench
go test -bench=. -benchmem ./...
```

## Testing Strategies

### Unit Testing

Test individual functions and methods in isolation:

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
            if !tt.wantErr && got == nil {
                t.Error("LoadScript() returned nil script")
            }
        })
    }
}
```

### Integration Testing

Test components working together:

```go
func TestGRPCIntegration(t *testing.T) {
    // Start test server
    server := NewTestServer(t)
    defer server.Stop()

    // Create client connection
    client := server.NewClient()
    
    // Test full workflow
    resp, err := client.LoadScript(ctx, &pb.LoadScriptRequest{
        Path: "./testdata/test.lua",
    })
    
    assert.NoError(t, err)
    assert.NotNil(t, resp)
}
```

### End-to-End Testing

Test complete workflows from client to server:

```go
func TestE2E_LoadAndExecute(t *testing.T) {
    // Setup
    app := NewTestApp(t)
    defer app.Close()

    // Load script
    loadResp, err := app.grpcClient.LoadScript(ctx, loadReq)
    assert.NoError(t, err)
    assert.True(t, loadResp.Success)

    // Execute script
    execResp, err := app.grpcClient.Execute(ctx, execReq)
    assert.NoError(t, err)
    assert.True(t, execResp.Success)
    assert.NotEmpty(t, execResp.Result)
}
```

### Load Testing

Test performance under load:

```go
func TestLoadSciptExecution(t *testing.T) {
    const numConcurrent = 100
    const numRequests = 1000

    var wg sync.WaitGroup
    errs := make(chan error, numConcurrent)

    for i := 0; i < numConcurrent; i++ {
        wg.Add(1)
        go func(id int) {
            defer wg.Done()
            for j := 0; j < numRequests/numConcurrent; j++ {
                _, err := client.Execute(ctx, req)
                if err != nil {
                    errs <- err
                }
            }
        }(i)
    }

    wg.Wait()
    close(errs)

    for err := range errs {
        t.Errorf("Execution failed: %v", err)
    }
}
```

## Testing Guidelines

### General Principles

1. **Table-Driven Tests**: Use for multiple test cases
2. **Test Isolation**: Each test should be independent
3. **Clear Error Messages**: Help debugging when tests fail
4. **Test Edge Cases**: Don't just test happy path
5. **Mock External Dependencies**: Isolate code under test
6. **Use Testify** or similar assertion libraries for readability

See sections below for specific testing patterns:
- **Testing Embedded Configuration**: See [Testing Embedded Configuration](#testing-embedded-configuration)
- **Testing Remote Logging**: See [Testing Remote Logging](#testing-remote-logging)
- **Testing Lua Full Access**: See [Testing Lua Full Access](#testing-lua-full-access)
- **Testing xiaotu Tool**: See [Testing xiaotu Tool](#testing-xiaotu-tool)

### Testing Embedded Configuration

```go
func TestEmbeddedConfig_PackAndUnpack(t *testing.T) {
    config := &Config{
        GRPC: GRPCConfig{
            Port: 50051,
            Host: "0.0.0.0",
        },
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

    // Verify packed size
    if len(packed) > 523 {
        t.Errorf("Packed config too large: %d bytes (max 523)", len(packed))
    }

    // Unpack config
    unpacked, err := UnpackMBXC(packed)
    if err != nil {
        t.Fatalf("UnpackMBXC failed: %v", err)
    }

    // Verify configuration values
    if unpacked.GRPC.Port != 50051 {
        t.Errorf("Port = %v, want 50051", unpacked.GRPC.Port)
    }
    if unpacked.GRPC.Host != "0.0.0.0" {
        t.Errorf("Host = %v, want 0.0.0.0", unpacked.GRPC.Host)
    }
}

func TestEmbeddedConfig_CRC32Validation(t *testing.T) {
    config := &Config{GRPC: GRPCConfig{Port: 50051}}

    packed, err := PackMBXC(config)
    if err != nil {
        t.Fatalf("PackMBXC failed: %v", err)
    }

    // Corrupt checksum
    packed[len(packed)-1] = ^packed[len(packed)-1]

    // Unpack should fail
    _, err = UnpackMBXC(packed)
    if err == nil {
        t.Error("Expected CRC32 validation error, got nil")
    }
}

func TestEmbeddedConfig_ReadFromBinary(t *testing.T) {
    // Create test binary with embedded config
    config := &Config{GRPC: GRPCConfig{Port: 50051}}
    packed, err := PackMBXC(config)
    if err != nil {
        t.Fatalf("PackMBXC failed: %v", err)
    }

    tempFile := t.TempDir() + "/test_binary"
    if err := os.WriteFile(tempFile, []byte("fake_binary"), 0644); err != nil {
        t.Fatalf("Failed to write binary: %v", err)
    }

    // Append config
    file, err := os.OpenFile(tempFile, os.O_APPEND|os.O_WRONLY, 0644)
    if err != nil {
        t.Fatalf("Failed to open binary: %v", err)
    }
    if _, err := file.Write(packed); err != nil {
        t.Fatalf("Failed to append config: %v", err)
    }
    file.Close()

    // Read config from binary
    readConfig, err := ReadEmbeddedConfig(tempFile)
    if err != nil {
        t.Fatalf("ReadEmbeddedConfig failed: %v", err)
    }

    if readConfig.GRPC.Port != 50051 {
        t.Errorf("Port = %v, want 50051", readConfig.GRPC.Port)
    }
}
```

### Testing Remote Logging

```go
func TestRemoteLogger_NonBlocking(t *testing.T) {
    conn, err := net.ListenUDP("udp", &net.UDPAddr{Port: 0})
    if err != nil {
        t.Fatalf("Failed to create UDP listener: %v", err)
    }
    defer conn.Close()

    logger := NewRemoteLogger(conn.LocalAddr().String(), 100)

    // Test non-blocking logging
    start := time.Now()
    logger.Log("info", "test message", nil)
    elapsed := time.Since(start)

    // Should return immediately (non-blocking)
    if elapsed > 10*time.Millisecond {
        t.Errorf("Log took too long: %v (should be < 10ms)", elapsed)
    }
}

func TestRemoteLogger_BufferOverflow(t *testing.T) {
    conn, err := net.ListenUDP("udp", &net.UDPAddr{Port: 0})
    if err != nil {
        t.Fatalf("Failed to create UDP listener: %v", err)
    }
    defer conn.Close()

    logger := NewRemoteLogger(conn.LocalAddr().String(), 10)

    // Fill buffer beyond capacity
    for i := 0; i < 100; i++ {
        logger.Log("info", fmt.Sprintf("message %d", i), nil)
    }

    // Should not block
    logger.Log("info", "final message", nil)

    // Wait a bit for some logs to flush
    time.Sleep(100 * time.Millisecond)
}

func TestRemoteLogger_CompactFormat(t *testing.T) {
    var receivedData []byte
    server, err := net.ListenPacket("udp", "127.0.0.1:0")
    if err != nil {
        t.Fatalf("Failed to start UDP server: %v", err)
    }
    defer server.Close()

    go func() {
        buf := make([]byte, 1024)
        n, _, _ := server.ReadFrom(buf)
        receivedData = buf[:n]
    }()

    logger := NewRemoteLogger(server.LocalAddr().String(), 100)
    logger.Log("info", "test", map[string]interface{}{"key": "value"})

    time.Sleep(100 * time.Millisecond)

    // Verify compact JSON format
    var entry map[string]interface{}
    if err := json.Unmarshal(receivedData, &entry); err != nil {
        t.Fatalf("Failed to unmarshal log entry: %v", err)
    }

    if entry["level"] != "info" {
        t.Errorf("level = %v, want info", entry["level"])
    }
    if entry["message"] != "test" {
        t.Errorf("message = %v, want test", entry["message"])
    }
}
```

### Testing Lua Full Access

```go
func TestLuaEngine_FullSystemAccess(t *testing.T) {
    engine := NewLuaEngine()

    // Test system command execution (should work)
    result, err := engine.Execute(`return os.execute("echo hello")`)
    if err != nil {
        t.Errorf("os.execute failed: %v", err)
    }
    if result == nil {
        t.Error("Expected result, got nil")
    }

    // Test file I/O (should work)
    tempFile := t.TempDir() + "/test.txt"
    result, err = engine.Execute(fmt.Sprintf(`
        local f = io.open("%s", "w")
        f:write("hello world")
        f:close()
        return true
    `, tempFile))
    if err != nil {
        t.Errorf("io.open failed: %v", err)
    }

    // Verify file was created
    if _, err := os.Stat(tempFile); os.IsNotExist(err) {
        t.Error("Expected file to be created")
    }
}

func TestLuaEngine_NetworkAccess(t *testing.T) {
    engine := NewLuaEngine()

    // Test network access (should work if allowed)
    result, err := engine.Execute(`
        local http = require("socket.http")
        local body, code = http.request("http://httpbin.org/get")
        return code
    `)
    if err != nil {
        t.Errorf("Network access failed: %v", err)
    }
    if result == nil || result != "200" {
        t.Errorf("Expected HTTP 200, got %v", result)
    }
}
```

### Testing xiaotu Tool

```go
func TestXiaotu_SetAndGet(t *testing.T) {
    // Create temporary config
    config := NewConfigStore()
    config.Set("grpc.port", 50051)
    config.Set("logging.remote_enabled", true)

    // Get values
    port, err := config.GetInt("grpc.port")
    if err != nil {
        t.Fatalf("GetInt failed: %v", err)
    }
    if port != 50051 {
        t.Errorf("Port = %v, want 50051", port)
    }

    enabled, err := config.GetBool("logging.remote_enabled")
    if err != nil {
        t.Fatalf("GetBool failed: %v", err)
    }
    if !enabled {
        t.Error("remote_enabled should be true")
    }
}

func TestXiaotu_Validation(t *testing.T) {
    tests := []struct {
        name    string
        config  *Config
        wantErr bool
    }{
        {
            name:    "valid config",
            config:  &Config{GRPC: GRPCConfig{Port: 50051}},
            wantErr: false,
        },
        {
            name:    "invalid port",
            config:  &Config{GRPC: GRPCConfig{Port: -1}},
            wantErr: true,
        },
        {
            name:    "missing required field",
            config:  &Config{},
            wantErr: true,
        },
    }

    for _, tt := range tests {
        t.Run(tt.name, func(t *testing.T) {
            err := ValidateConfig(tt.config)
            if (err != nil) != tt.wantErr {
                t.Errorf("ValidateConfig() error = %v, wantErr %v", err, tt.wantErr)
            }
        })
    }
}
```

### General Principles

1. **Table-Driven Tests**: Use for multiple test cases
2. **Test Isolation**: Each test should be independent
3. **Clear Error Messages**: Help debugging when tests fail
4. **Test Edge Cases**: Don't just test happy path
5. **Mock External Dependencies**: Isolate the code under test
6. **Use Testify** or similar assertion libraries for readability

### Test Structure

```go
func TestComponent_FunctionName(t *testing.T) {
    // Setup
    component := NewComponent()
    defer component.Close()

    tests := []struct {
        name    string
        input   InputType
        want    OutputType
        wantErr bool
    }{
        // Test cases...
    }

    for _, tt := range tests {
        t.Run(tt.name, func(t *testing.T) {
            // Act
            got, err := component.FunctionName(tt.input)

            // Assert
            if (err != nil) != tt.wantErr {
                t.Errorf("FunctionName() error = %v, wantErr %v", err, tt.wantErr)
                return
            }
            if !tt.wantErr && !reflect.DeepEqual(got, tt.want) {
                t.Errorf("FunctionName() = %v, want %v", got, tt.want)
            }
        })
    }
}
```

### Testing Lua Integration

```go
func TestLuaEngine_Execute(t *testing.T) {
    engine := NewLuaEngine()

    // Test valid Lua code
    result, err := engine.Execute(`print("hello")`)
    assert.NoError(t, err)
    assert.NotNil(t, result)

    // Test syntax error
    _, err = engine.Execute(`print("hello`)
    assert.Error(t, err)
}

func TestLuaEngine_CallFunction(t *testing.T) {
    engine := NewLuaEngine()
    engine.LoadScript(`testdata/functions.lua`)

    // Test function call
    result, err := engine.CallFunction("functions", "add", []string{"1", "2"})
    assert.NoError(t, err)
    assert.Equal(t, "3", result)
}
```

### Testing gRPC Services

```go
func TestScriptService_LoadScript(t *testing.T) {
    // Setup mock Lua engine
    mockLua := NewMockLuaEngine()
    server := NewTestServer(mockLua)
    client := server.NewClient()

    // Test
    req := &pb.LoadScriptRequest{Path: "./testdata/test.lua"}
    resp, err := client.LoadScript(context.Background(), req)

    // Assert
    assert.NoError(t, err)
    assert.NotNil(t, resp.Script)
    assert.True(t, resp.Success)
}
```

### Testing MCP Integration

```go
func TestMCPServer_ToolDiscovery(t *testing.T) {
    // Setup
    server := NewTestMCPServer(t)
    client := NewTestMCPClient(server)

    // Test tool discovery
    tools, err := client.ListTools()
    assert.NoError(t, err)
    assert.NotEmpty(t, tools)

    // Verify tool schema
    for _, tool := range tools {
        assert.NotEmpty(t, tool.Name)
        assert.NotEmpty(t, tool.Description)
        assert.NotEmpty(t, tool.InputSchema)
    }
}
```

### Testing Authentication

```go
func TestAuth_MTLSValidation(t *testing.T) {
    // Test valid certificate
    validCreds := LoadTestCertificate("valid.crt")
    resp, err := client.WithCreds(validCreds).LoadScript(ctx, req)
    assert.NoError(t, err)

    // Test invalid certificate
    invalidCreds := LoadTestCertificate("invalid.crt")
    _, err = client.WithCreds(invalidCreds).LoadScript(ctx, req)
    assert.Error(t, err)
    assert.Equal(t, codes.Unauthenticated, status.Code(err))
}
```

### Testing Concurrency

```go
func TestConcurrent_ScriptExecution(t *testing.T) {
    engine := NewLuaEngine()

    const numGoroutines = 10
    var wg sync.WaitGroup
    results := make(chan *ExecuteResult, numGoroutines)

    for i := 0; i < numGoroutines; i++ {
        wg.Add(1)
        go func() {
            defer wg.Done()
            result, err := engine.Execute(`return 1 + 1`)
            if err == nil {
                results <- result
            }
        }()
    }

    wg.Wait()
    close(results)

    count := 0
    for range results {
        count++
    }
    assert.Equal(t, numGoroutines, count)
}
```

### Testing Error Handling

```go
func TestErrorHandling_ScriptNotFound(t *testing.T) {
    engine := NewLuaEngine()

    _, err := engine.LoadScript("/nonexistent.lua")
    assert.Error(t, err)
    assert.True(t, errors.Is(err, ErrScriptNotFound))
}
```

## Mocking External Dependencies

### Using Interfaces

```go
type LuaEngine interface {
    LoadScript(path string) (*Script, error)
    Execute(code string) (*Result, error)
}

type MockLuaEngine struct {
    loadScriptFunc func(path string) (*Script, error)
    executeFunc    func(code string) (*Result, error)
}

func (m *MockLuaEngine) LoadScript(path string) (*Script, error) {
    if m.loadScriptFunc != nil {
        return m.loadScriptFunc(path)
    }
    return &Script{}, nil
}

func (m *MockLuaEngine) Execute(code string) (*Result, error) {
    if m.executeFunc != nil {
        return m.executeFunc(code)
    }
    return &Result{}, nil
}
```

### Using Mock Libraries

Consider using:
- `gomock`: Generate mocks from interfaces
- `testify/mock`: Manual mocking
- `mockery`: Auto-generate mocks

## Test Files

### Test Data Organization

```
pkg/lua/
├── engine.go
├── engine_test.go
├── loader.go
├── loader_test.go
└── testdata/
    ├── valid.lua
    ├── invalid.lua
    └── functions.lua
```

### Example Test Data

testdata/valid.lua:
```lua
function add(a, b)
    return a + b
end

function greet(name)
    return "Hello, " .. name
end
```

## CI/CD Integration

### GitHub Actions Example

```yaml
name: Test
on: [push, pull_request]
jobs:
  test:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v3
      - uses: actions/setup-go@v4
        with:
          go-version: '1.25.4'
      - name: Run tests
        run: make test
      - name: Run tests with race detector
        run: make test-race
      - name: Check coverage
        run: make test-coverage
```

## Performance Testing

### Benchmark Example

```go
func BenchmarkLuaEngine_Execute(b *testing.B) {
    engine := NewLuaEngine()
    code := `return 1 + 1`

    b.ResetTimer()
    for i := 0; i < b.N; i++ {
        engine.Execute(code)
    }
}
```

### Profiling

```bash
# CPU profiling
go test -cpuprofile=cpu.prof -bench=.
go tool pprof cpu.prof

# Memory profiling
go test -memprofile=mem.prof -bench=.
go tool pprof mem.prof
```