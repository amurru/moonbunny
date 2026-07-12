# gRPC API Guide

The gRPC API is the primary interface for programmatic interaction. It runs on
the configured port (default `:50051`) and supports optional mTLS
authentication.

## Services

Moonbunny exposes four service groups:

### ScriptService

Script lifecycle management.

| Method | Description |
|---|---|
| `ListScripts` | List all loaded scripts |
| `LoadScript` | Load a script by name and source |
| `UnloadScript` | Unload a script by name |
| `ReloadScript` | Reload a script (re-read source) |
| `GetScriptInfo` | Get metadata about a loaded script |
| `Validate` | Validate script syntax without executing |
| `StreamScriptUpdates` | Real-time streaming of script and tool lifecycle events |

### ExecutionService

Script execution.

| Method | Description |
|---|---|
| `Execute` | Execute inline source or a named script function |
| `ExecuteBatch` | Execute multiple scripts in sequence |
| `ExecuteStream` | Execute with real-time output streaming |
| `GetExecutionStatus` | Get the status of a specific execution |
| `ListExecutions` | List execution history |

### StatusService

Health and metrics.

| Method | Description |
|---|---|
| `GetHealth` | Server health check |
| `GetVersion` | Get server version |
| `GetStats` | Aggregate execution statistics |
| `GetVMStats` | Lua VM memory and state info |
| `GetExecutionStats` | Per-script execution statistics |

### ToolRegistryService

Dynamic tool registration and invocation. Registered tools also surface in the
MCP `tools/list` endpoint.

| Method | Description |
|---|---|
| `ListTools` | List all registered tools |
| `GetToolDetails` | Get details of a specific tool |
| `RegisterTool` | Register a Lua function as a named tool |
| `UnregisterTool` | Remove a tool registration (returns tool info) |
| `UpdateTool` | Update tool metadata without re-registration |
| `CallTool` | Call a registered tool by name (validates arguments against input schema) |

## Go Client Example

```go
package main

import (
    "context"
    "log"
    "time"

    "google.golang.org/grpc"
    "google.golang.org/grpc/credentials/insecure"

    pb "shodow/moonbunny/proto"
)

func main() {
    conn, err := grpc.NewClient("localhost:50051",
        grpc.WithTransportCredentials(insecure.NewCredentials()))
    if err != nil {
        log.Fatal(err)
    }
    defer conn.Close()

    ctx := context.Background()
    exec := pb.NewExecutionServiceClient(conn)

    // Run inline Lua.
    res, err := exec.Execute(ctx, &pb.ExecuteRequest{
        Source: `print("hello from moonbunny")`,
    })
    if err != nil {
        log.Fatal(err)
    }
    log.Printf("status=%v output=%q", res.Result.Status, res.Result.Output)
}
```

## Loading and Calling Named Scripts

```go
sc := pb.NewScriptServiceClient(conn)
ctx := context.Background()

// Load a script.
sc.LoadScript(ctx, &pb.LoadScriptRequest{
    Name:   "math",
    Source: `function add(a, b) return a + b end`,
})

// Call a function from the loaded script.
exec := pb.NewExecutionServiceClient(conn)
res, _ := exec.Execute(ctx, &pb.ExecuteRequest{
    ScriptName:   "math",
    FunctionName: "add",
    Args:         []string{"2", "3"},
})
log.Printf("2 + 3 = %s", res.Result.Output)
```

## Streaming Execution

`ExecuteStream` returns execution output in real-time via server-side
streaming:

```go
stream, err := exec.ExecuteStream(ctx, &pb.ExecuteRequest{
    Source: `
        for i = 1, 5 do
            print("step", i)
            -- Simulate work
            for j = 1, 1000000 do end
        end
    `,
})
if err != nil {
    log.Fatal(err)
}

for {
    chunk, err := stream.Recv()
    if err == io.EOF {
        break
    }
    if err != nil {
        log.Fatal(err)
    }
    log.Printf("[%s] %s", chunk.Type, chunk.Data)
}
```

Stream chunk types: `stdout`, `stderr`, `progress`, `result`, `error`.

## Tool Registration

Register Lua functions as named tools that can be discovered and called by both
gRPC and MCP clients:

```go
treg := pb.NewToolRegistryServiceClient(conn)

// Register a tool.
treg.RegisterTool(ctx, &pb.RegisterToolRequest{
    Name:         "encrypt_file",
    Description:  "Encrypt a file with AES-256",
    ScriptName:   "crypto",
    FunctionName: "encrypt",
    Enabled:      true,
    InputSchema:  `{"type":"object","properties":{"path":{"type":"string"},"key":{"type":"string"}}}`,
})

// Update tool metadata without re-registration.
newDesc := "Encrypt a file with AES-256-GCM"
treg.UpdateTool(ctx, &pb.UpdateToolRequest{
    Name:        "encrypt_file",
    Description: &newDesc,
})

// Call it.
treg.CallTool(ctx, &pb.CallToolRequest{
    Name: "encrypt_file",
    Arguments: map[string]string{
        "path": "/tmp/secret.txt",
        "key":  "my-encryption-key",
    },
})

// Unregister (response includes the removed tool's info).
res, _ := treg.UnregisterTool(ctx, &pb.UnregisterToolRequest{Name: "encrypt_file"})
log.Printf("removed tool: %s", res.Tool.Name)
```

### Input Validation

When a tool has an `input_schema`, `CallTool` validates arguments against the
JSON Schema before executing the Lua function. The server checks:

- **required** - all listed properties must be present
- **enum** - values must match one of the allowed options
- **pattern** - string values must match the regex
- **minLength / maxLength** - string length constraints

If validation fails, `CallTool` returns `InvalidArgument` without running the
script. Unknown arguments not listed in the schema are allowed.

Empty or malformed schemas are silently skipped (no validation). This means
tools registered without an `input_schema` accept any arguments.

### Streaming Tool Events

`StreamScriptUpdates` provides real-time notifications for both script and tool
lifecycle events. Subscribe once and receive events as scripts load/unload and
tools register/unregister:

```go
sc := pb.NewScriptServiceClient(conn)
stream, _ := sc.StreamScriptUpdates(ctx, &emptypb.Empty{})

for {
    ev, err := stream.Recv()
    if err == io.EOF {
        break
    }
    if err != nil {
        log.Fatal(err)
    }
    switch ev.EventType {
    case pb.ScriptUpdateEvent_EVENT_TYPE_LOADED:
        log.Printf("script loaded: %s", ev.ScriptName)
    case pb.ScriptUpdateEvent_EVENT_TYPE_UNLOADED:
        log.Printf("script unloaded: %s", ev.ScriptName)
    case pb.ScriptUpdateEvent_EVENT_TYPE_TOOL_REGISTERED:
        log.Printf("tool registered: %s", ev.ScriptName)
    case pb.ScriptUpdateEvent_EVENT_TYPE_TOOL_UNREGISTERED:
        log.Printf("tool unregistered: %s", ev.ScriptName)
    }
}
```

Event types: `LOADED`, `UNLOADED`, `RELOADED`, `MODIFIED`, `TOOL_REGISTERED`,
`TOOL_UNREGISTERED`.

## Using grpcurl

For ad-hoc testing, use `grpcurl`:

```bash
# List scripts
grpcurl -plaintext localhost:50051 moonbunny.ScriptService/ListScripts

# Execute Lua
grpcurl -plaintext -d '{"source": "print(42)"}' \
  localhost:50051 moonbunny.ExecutionService/Execute

# Health check
grpcurl -plaintext localhost:50051 moonbunny.StatusService/GetHealth

# List registered tools
grpcurl -plaintext localhost:50051 moonbunny.ToolRegistryService/ListTools
```

## With mTLS

When mTLS is enabled, use the client certificate and key:

```bash
grpcurl -cacert certs/ca.crt \
  -cert certs/server.crt \
  -key certs/server.key \
  localhost:50051 moonbunny.StatusService/GetHealth
```

```go
creds := credentials.NewTLS(&tls.Config{
    ServerName:   "localhost",
    Certificates: []tls.Certificate{clientCert},
    RootCAs:      caCertPool,
})
conn, err := grpc.NewClient("localhost:50051", grpc.WithTransportCredentials(creds))
```

## Best Practices

1. **Always check `ValidateContext` errors** -- the server rejects unauthenticated
   requests
2. **Use `Validate` before `LoadScript`** to catch syntax errors early
3. **Set resource limits** via config (`lua.max_memory_mb`, `lua.timeout_seconds`)
4. **Use streaming for long-running scripts** to get real-time progress
5. **Clean up tools** with `UnregisterTool` when no longer needed
