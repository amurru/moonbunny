# Architecture

Moonbunny is structured as a single Go binary with embedded configuration that
serves two protocols (gRPC and MCP) from a shared Lua engine.

## High-Level Layout

```
cmd/moonbunny  ── reads embedded config ── starts ──┬── pkg/grpc (gRPC :50051, mTLS)
                                                    └── pkg/mcp  (Streamable HTTP :50052, mTLS)
pkg/grpc, pkg/mcp ── embed ── pkg/lua   (gopher-lua VM + system/io/network modules)
                   ── log ──── pkg/remote (async UDP logger)
cmd/xiaotu ──────────────── pkg/config (MBXC pack/unpack + JSON file + SetKey/GetKey)
pkg/certs ───────────────── CA + server certificate generation (-gen-cert)
proto/   ────────────────── generated gRPC stubs (moonbunny.proto, lua.proto)
```

## Startup Sequence

```
┌─────────────┐     ┌──────────────┐     ┌─────────────┐
│ xiaotu pack │────>│ moonbunny    │────>│ Config      │
│ (build-time)│     │ binary       │     │ Read        │
└─────────────┘     └──────┬───────┘     └──────┬──────┘
                           │                    │
                           v                    v
                    ┌──────────────┐    ┌──────────────┐
                    │ Lua Engine   │    │ Remote Logger│
                    │ (pkg/lua)    │    │ (pkg/remote) │
                    └──────┬───────┘    └──────────────┘
                           │
              ┌────────────┼────────────┐
              v            v            v
       ┌──────────┐ ┌──────────┐ ┌──────────┐
       │ gRPC     │ │ MCP      │ │ Certs    │
       │ :50051   │ │ :50052   │ │ (mTLS)   │
       └──────────┘ └──────────┘ └──────────┘
```

## Package Responsibilities

### `cmd/moonbunny` -- Server Entrypoint

Reads embedded or file-based configuration, validates it, starts the remote
logger, initialises the Lua engine, and starts gRPC and MCP servers. Supports
the `-gen-cert` flag for certificate generation.

### `cmd/xiaotu` -- Configuration CLI

Standalone CLI tool for managing the embedded configuration. Reads and writes
`moonbunny.json`, supports dotted-key get/set, MBXC pack/unpack, and
validation.

### `pkg/grpc` -- gRPC Services

Implements four service groups over a shared Lua engine instance:

- **ScriptService** -- List, Load, Unload, Reload, GetInfo, Validate scripts
- **ExecutionService** -- Execute, ExecuteBatch, ExecuteStream, GetExecutionStatus, ListExecutions
- **StatusService** -- GetHealth, GetVersion, GetStats, GetVMStats, GetExecutionStats
- **ToolRegistryService** -- ListTools, GetToolDetails, RegisterTool, UnregisterTool, CallTool

Uses mTLS for authentication when configured. Each request goes through
`ValidateContext` before reaching the handler.

### `pkg/mcp` -- MCP Interface

Streamable HTTP server (built on the official Go MCP SDK) implementing the
Model Context Protocol over `/mcp`, with optional mutual TLS. Exposes:

- initialize
- tools/list (built-in `execute_lua` + any tools registered via gRPC, kept in
  sync live)
- tools/call (by name with arguments, or inline Lua via `execute_lua`)

The tool catalog is sourced from the gRPC `ToolRegistry` and re-synced whenever
tools are registered or unloaded. Cancelling a request kills the in-flight Lua
run via context cancellation.

### `pkg/lua` -- Lua Engine

Wrapper around [gopher-lua](https://github.com/yuin/gopher-lua) providing:

- Script lifecycle management (Load, Unload, Reload)
- Execution with output capture
- Streaming execution via channel-based sink
- Script validation
- System modules: `system` (shell/cmd), `io` (file read/write/remove/rename),
  `network` (HTTP GET/simple server)
- Memory and timeout guards

!!! warning "Full System Access"
    The Lua engine intentionally provides **full system access** -- shell
    execution, unrestricted file I/O, network access. Access control is enforced
    at the transport level (mTLS).

### `pkg/config` -- Embedded Configuration

Implements the MBXC binary format for packing JSON config at the end of the
binary. Supports dotted-key get/set for individual config values, JSON file
persistence, and structural validation.

### `pkg/remote` -- Remote UDP Logger

Async fire-and-forget UDP logger with a 100-entry buffer. Logs are serialised
as JSON and sent to a configurable remote endpoint. Drops silently on buffer
full or write failure -- never blocks the application.

### `pkg/certs` -- Certificate Generation

Generates a self-signed CA and server certificate for mTLS transport. Server
cert is issued by SHA-256 fingerprint (no CA pool), valid for `localhost` and
`127.0.0.1`.

### `proto/` -- Protocol Definitions

Protobuf definitions for gRPC services and MCP data types. Generated Go stubs
are committed to the repository.

## Data Flow: Execute Script

```
Client                        moonbunny
  │                               │
  │── gRPC ── ExecuteRequest ───>│  pkg/grpc
  │    (source or script_name)    │
  │                               │
  │                               v
  │                          ValidateContext (mTLS check)
  │                               │
  │                               v
  │                          pkg/lua
  │                          ┌──────────┐
  │                          │ Create VM │
  │                          │ Load src   │
  │                          │ Run func   │
  │                          │ Capture    │
  │                          │ output     │
  │                          └──────────┘
  │                               │
  │                               v
  │                          pkg/remote (async log)
  │                               │
  │<── ExecuteReply ─────────────│
  │    (result, output)          │
```

## Data Flow: MCP Tools/Call

```
AI Agent                      moonbunny
  │                               │
  │── HTTP POST ── tools/list ──>│  pkg/mcp
  │                               │
  │<── { built-in: execute_lua,  │
  │      registered tools... }   │
  │                               │
  │── tools/call ───────────────>│
  │    (source or name + args)   │
  │                               v
  │                          pkg/lua
  │                          ┌──────────┐
  │                          │ Execute   │
  │                          └──────────┘
  │                               │
  │<── { content, isError } ─────│
```

## Deployment Topology

```
┌──────────┐     mTLS gRPC      ┌──────────────┐
│ gRPC     │───────────────────>│              │
│ Client   │                    │   moonbunny  │
└──────────┘                    │   server     │
                                │              │
┌──────────┐     HTTP/SSE       │  ┌─────────┐ │
│ AI Agent │───────────────────>│  │ Lua VM  │ │
└──────────┘                    │  └─────────┘ │
                                └──────┬───────┘
                                       │ UDP
                                       v
                                ┌──────────────┐
                                │ Admin Logger │
                                │ (port 5140)  │
                                └──────────────┘
```

## Protocol Buffers

The primary proto file is `proto/moonbunny.proto`, which defines:

- `ScriptService` -- script CRUD
- `ExecutionService` -- script execution
- `StatusService` -- health and statistics
- `ToolRegistryService` -- tool registration and invocation

A secondary file `proto/lua.proto` defines deferred services for VM pool,
sandbox, debugger, and event streaming (not yet implemented).

For full details, see the [Protocol Buffers reference](reference/proto.md).
