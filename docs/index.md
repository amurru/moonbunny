# Moonbunny

**Intelligence security spearhead tool** -- an embedded Lua scripting engine
with a gRPC API and an MCP (Model Context Protocol) interface, all bundled
into a single Go binary with embedded configuration.

## Why Moonbunny?

Moonbunny lets you **load and run Lua scripts** over gRPC, or let an AI agent
drive them over the Model Context Protocol. Configuration is embedded directly
into the binary at build time so a single artifact deploys to a remote host
with zero runtime dependencies.

The Lua engine provides **full system access** -- shell execution, unrestricted
file I/O, network, environment variables -- making it suitable for security
tooling, system automation, and incident response workflows.

## Features

<div class="grid cards" markdown>

-   :rocket: **Lua Script Engine** -- Embedded [gopher-lua](https://github.com/yuin/gopher-lua) VM
    with `system`, `io`, and `network` modules providing full system access.

-   :material-api: **gRPC API** -- Script management, execution (sync, batch,
    streaming), tool registration, health and statistics endpoints.

-   :material-cloud-braces: **MCP Interface** -- Streamable HTTP server exposing
    `tools/list` and `tools/call` for AI agents to discover and invoke scripts
    as tool calls (optional mTLS).

-   :material-lock: **mTLS Transport** -- Optional mutual TLS with built-in
    certificate generation for authenticated transport.

-   :material-chart-timeline-variant: **Remote UDP Logging** -- Fire-and-forget
    telemetry to an admin endpoint via async UDP logger.

-   :material-package-variant-closed: **Embedded Configuration** -- MBXC binary
    format packed at the end of the binary. Single artifact deployment.

-   :material-wrench: **xiaotu** -- Companion CLI to edit, validate, and pack
    configuration into the binary.

</div>

## Status

Implemented and tested (race-clean):

| Service | Methods |
|---|---|
| `ScriptService` | List, Load, Unload, Reload, GetInfo, Validate |
| `ExecutionService` | Execute, ExecuteBatch, ExecuteStream (real-time), GetExecutionStatus, ListExecutions |
| `StatusService` | GetHealth, GetVersion, GetStats, GetVMStats, GetExecutionStats |
| `ToolRegistryService` | ListTools, GetToolDetails, RegisterTool, UnregisterTool, CallTool |
| MCP | `initialize`, `tools/list` (built-in `execute_lua` + registered tools), `tools/call` |

**Not yet implemented** (proto defined, return `Unimplemented`):
`CancelExecution`, `StreamScriptUpdates`, `PolicyService`, and all services in
`proto/lua/` (VM pool, sandbox, debugger, events). `xiaotu configure`
(interactive) is a stub -- use the individual subcommands.

## Quick Links

- [Getting Started](getting-started.md) -- build, configure, and run
- [Architecture](architecture.md) -- system design and package map
- [gRPC API Guide](guides/grpc-api.md) -- using the gRPC services
- [MCP Interface](guides/mcp-interface.md) -- AI agent integration
- [Lua Scripts](guides/lua-scripts.md) -- writing scripts for the engine
- [Configuration Reference](reference/configuration.md) -- all config options
- [xiaotu CLI](reference/xiaotu.md) -- configuration management tool
- [Security](security.md) -- authentication and threat model
- [Development](development.md) -- building, testing, contributing

## License

MIT -- see [LICENSE](https://github.com/shodow/moonbunny/blob/main/LICENSE).
