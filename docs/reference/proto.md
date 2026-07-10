# Protocol Buffers Reference

Moonbunny uses Protocol Buffers to define its gRPC services and data types.
The primary proto file is `proto/moonbunny.proto`. A secondary file
`proto/lua.proto` defines deferred services.

## proto/moonbunny.proto

Package: `moonbunny`

### Services

#### `ScriptService`

Script lifecycle management.

| RPC | Input | Output | Description |
|---|---|---|---|
| `ListScripts` | `Empty` | `ListScriptsResponse` | List all loaded scripts |
| `LoadScript` | `LoadScriptRequest` | `LoadScriptResponse` | Load a script by name and source |
| `UnloadScript` | `UnloadScriptRequest` | `Empty` | Unload a script by name |
| `ReloadScript` | `ReloadScriptRequest` | `LoadScriptResponse` | Reload a script |
| `GetScriptInfo` | `GetScriptInfoRequest` | `ScriptInfo` | Get script metadata |
| `Validate` | `ValidateRequest` | `ValidateResponse` | Validate script syntax |

**LoadScriptRequest:**

```protobuf
message LoadScriptRequest {
    string name = 1;      // Unique script name
    string source = 2;    // Lua source code
}
```

**ScriptInfo:**

```protobuf
message ScriptInfo {
    string name = 1;        // Script name
    string source = 2;      // Source code
    string source_file = 3; // Source file path (if loaded from file)
    int64 loaded_at = 4;    // Unix timestamp of load time
    int64 execution_count = 5; // Number of executions
    repeated string functions = 6; // Defined functions
}
```

#### `ExecutionService`

Script execution.

| RPC | Input | Output | Description |
|---|---|---|---|
| `Execute` | `ExecuteRequest` | `ExecuteResponse` | Execute inline source or named function |
| `ExecuteBatch` | `ExecuteBatchRequest` | `ExecuteBatchResponse` | Execute multiple scripts in sequence |
| `ExecuteStream` | `ExecuteRequest` | `stream ExecuteStreamChunk` | Execute with streaming output |
| `GetExecutionStatus` | `GetExecutionStatusRequest` | `ExecutionStatus` | Get execution status |
| `ListExecutions` | `ListExecutionsRequest` | `ListExecutionsResponse` | List execution history |

**ExecuteRequest:**

```protobuf
message ExecuteRequest {
    string source = 1;        // Inline Lua source (mutually exclusive with script_name)
    string script_name = 2;   // Loaded script name
    string function_name = 3; // Function to call within the script
    repeated string args = 4; // String arguments to pass to the function
}
```

**ExecuteResponse:**

```protobuf
message ExecuteResponse {
    ExecutionResult result = 1;
}

message ExecutionResult {
    ExecutionStatus status = 1; // SUCCESS, ERROR, TIMEOUT
    string output = 2;          // Captured stdout
    string error = 3;           // Error message (if any)
    double duration_ms = 4;     // Execution duration in milliseconds
    string execution_id = 5;    // Unique execution identifier
}
```

**ExecuteStreamChunk:**

```protobuf
message ExecuteStreamChunk {
    string type = 1;      // "stdout", "stderr", "progress", "result", "error"
    string data = 2;      // Chunk data
    int32 sequence = 3;   // Monotonic chunk sequence number
}
```

#### `StatusService`

Health and metrics.

| RPC | Input | Output | Description |
|---|---|---|---|
| `GetHealth` | `Empty` | `HealthResponse` | Server health check |
| `GetVersion` | `Empty` | `VersionResponse` | Get server version |
| `GetStats` | `Empty` | `StatsResponse` | Aggregate statistics |
| `GetVMStats` | `Empty` | `VMStatsResponse` | Lua VM memory and state |
| `GetExecutionStats` | `Empty` | `ExecutionStatsResponse` | Per-script statistics |

**HealthResponse:**

```protobuf
message HealthResponse {
    string status = 1;       // "SERVING", "NOT_SERVING"
    int64 uptime_seconds = 2;
}
```

**StatsResponse:**

```protobuf
message StatsResponse {
    int64 total_executions = 1;
    int64 successful_executions = 2;
    int64 failed_executions = 3;
    int64 timed_out_executions = 4;
    int32 active_scripts = 5;
    double avg_execution_time_ms = 6;
    int32 registered_tools = 7;
}
```

#### `ToolRegistryService`

Dynamic tool registration.

| RPC | Input | Output | Description |
|---|---|---|---|
| `ListTools` | `Empty` | `ListToolsResponse` | List all registered tools |
| `GetToolDetails` | `GetToolDetailsRequest` | `ToolDetails` | Get tool details |
| `RegisterTool` | `RegisterToolRequest` | `Empty` | Register a Lua function as a tool |
| `UnregisterTool` | `UnregisterToolRequest` | `Empty` | Remove a tool registration |
| `CallTool` | `CallToolRequest` | `CallToolResponse` | Call a registered tool |

**RegisterToolRequest:**

```protobuf
message RegisterToolRequest {
    string name = 1;           // Tool name (must be unique)
    string description = 2;    // Human-readable description
    string script_name = 3;    // Lua script containing the function
    string function = 4;       // Lua function name to call
    map<string, string> parameters = 5; // Parameter name -> type mapping
}
```

**CallToolRequest:**

```protobuf
message CallToolRequest {
    string name = 1;                       // Registered tool name
    map<string, string> arguments = 2;     // Named arguments
}
```

### Deferred RPCs

These are defined in the proto but return `Unimplemented`:

- `ExecutionService.CancelExecution`
- `ExecutionService.StreamScriptUpdates`

## proto/lua.proto

Package: `moonbunny.lua`

This file defines services and types for advanced Lua engine features that
are **not yet implemented**:

- **VM Pool** -- pooling and reuse of Lua VM instances
- **Sandbox** -- sandboxed execution environment with restricted access
- **Debugger** -- script debugging protocol
- **Events** -- event streaming from Lua engine

### Messages (defined)

```protobuf
message VMPoolConfig {
    int32 min_pool_size = 1;
    int32 max_pool_size = 2;
    int64 vm_idle_timeout_seconds = 3;
}

message SandboxConfig {
    bool enabled = 1;
    bool allow_exec = 2;
    bool allow_io = 3;
    bool allow_network = 4;
    repeated string allowed_paths = 5;
}

message DebuggerConfig {
    bool enabled = 1;
    int32 port = 2;
    string host = 3;
}

message LuaEvent {
    string event_type = 1;    // "script_loaded", "execution_started",
                              // "execution_completed", "error", "tool_registered"
    string script_name = 2;
    string execution_id = 3;
    int64 timestamp = 4;
    map<string, string> metadata = 5;
}
```

### Services (defined, not implemented)

| Service | RPC | Description |
|---|---|---|
| `VMPoolService` | `AcquireVM`, `ReleaseVM` | VM lifecycle management |
| `SandboxService` | `SetSandboxPolicy`, `GetSandboxPolicy` | Sandbox configuration |
| `DebuggerService` | `AttachDebugger`, `DetachDebugger`, `SetBreakpoint`, `ClearBreakpoint`, `StepOver`, `StepInto`, `Continue` | Lua script debugging |
| `EventService` | `Subscribe`, `Unsubscribe`, `StreamEvents` | Event streaming |

## Generating Code

```bash
# Regenerate Go stubs from proto files
make protogen

# Or manually:
protoc --go_out=. --go_opt=paths=source_relative \
    --go-grpc_out=. --go-grpc_opt=paths=source_relative \
    proto/moonbunny.proto proto/lua.proto
```

## Proto File Locations

- `proto/moonbunny.proto` -- active service definitions
- `proto/lua.proto` -- deferred Lua engine service definitions
- Generated Go stubs are committed under `proto/`
