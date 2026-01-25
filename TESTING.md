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