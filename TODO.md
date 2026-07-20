# Moonbunny Development Plan

This document tracks features to implement and their subtasks. Mark items as done when completed.

> **Current status (branch `feat/grpc-lua-engine`):** Phases 1, 1b, 2 (moonbunny.proto),
> 3 (Lua engine), 4 (Script/Execution/Status/ToolRegistry services), 5 (mTLS + gen-cert), and the
> 7 (MCP tools/list + tools/call) and 8 (unit/integration tests) core items are **done**.
> See the accurate summary at the bottom of this file. The granular checkboxes below
> predate that work and are not fully reconciled - trust the **Completed in this branch**
> section for what actually exists.


## Phase 1: Project Foundation

### Feature: Project Structure & Build System
- [x] Initialize Go module and project structure
  - [x] Create directory structure (cmd/, pkg/, proto/, scripts/, config/, docs/)
  - [x] Set up go.mod with dependencies
  - [x] Create Makefile with build, lint, test targets
  - [ ] Set up pre-commit hooks

### Feature: Basic Services
- [x] Create gRPC server stub
- [x] Create MCP server stub
- [x] Create Lua engine stub
- [x] Create config package stub

### Feature: Documentation
- [x] Create AGENTS.md with development guide
- [x] Create CODE_STYLE.md with code style guidelines
- [x] Create TESTING.md with testing strategies
- [x] Create SECURITY.md with security best practices
- [x] Create API_GUIDE.md with API patterns
- [x] Create comprehensive README.md
- [x] Create protocol buffer definitions

## Phase 1b: Refactoring for Remote Deployment

### Feature: Remove Old Configuration
- [ ] Delete config.yaml and config directory
- [ ] Remove YAML dependency from go.mod
- [ ] Remove config.Load() function from config package
- [ ] Update main.go to remove config file references

### Feature: Packed Binary Configuration
- [ ] Define MBXC (MoonBunny eXtended Config) binary format
  - [ ] Magic header (4 bytes): "MBXC"
  - [ ] Version (2 bytes): 0x0001
  - [ ] Config length (4 bytes): size of config data
  - [ ] Config data (variable): JSON/YAML config
  - [ ] CRC32 checksum (4 bytes): validate integrity
  - [ ] Total: 523 bytes max
- [ ] Implement binary config reading
  - [ ] Read last 523 bytes of binary file
  - [ ] Validate magic header and version
  - [ ] Extract config data
  - [ ] Verify CRC32 checksum
- [ ] Implement binary config writing
  - [ ] Append config section to binary file
  - [ ] Calculate CRC32 checksum
  - [ ] Ensure binary integrity (append-only, no modification)
- [ ] Add error handling
  - [ ] Error code 1: No config section found
  - [ ] Error code 2: Invalid config format
  - [ ] Error code 3: Corrupted checksum
  - [ ] Meaningful error messages with xiaotu usage instructions

### Feature: Config Startup Validation
- [ ] Add startup check in main.go
  - [ ] Check for embedded config section
  - [ ] Validate config format and checksum
  - [ ] Exit with error code if config invalid
  - [ ] Display helpful error messages
  - [ ] Show xiaotu usage instructions

### Feature: Remote UDP Logging
- [ ] Implement remote UDP logger
  - [ ] Create UDP logger with target endpoint config
  - [ ] Implement small async buffer (100 entries, ~15-20KB RAM)
  - [ ] Fire-and-forget pattern (no blocking on application)
  - [ ] Compact JSON format for log entries
  - [ ] Silent drop on network failures
- [ ] Implement log buffer
  - [ ] Circular buffer with 100 entry limit
  - [ ] Async flush to UDP endpoint
  - [ ] Configurable flush interval
  - [ ] Drop oldest entries when buffer full
- [ ] Remove stdout/stderr logging
  - [ ] No local file logging
  - [ ] All logs sent to remote endpoint
  - [ ] Silent failures (no local output)

### Feature: Remove Lua Sandbox
- [ ] Remove sandbox restrictions
  - [ ] Enable all Lua standard modules
  - [ ] Enable os.execute() for system commands
  - [ ] Enable io.open() for file I/O
  - [ ] Enable os.remove() for file deletion
  - [ ] Enable full filesystem access
  - [ ] Enable network access
- [ ] Update SECURITY.md
  - [ ] Document full system access risks
  - [ ] Add warnings about unrestricted Lua
  - [ ] Remove sandbox-related security guidelines

### Feature: Create xiaotu Tool
- [ ] Create cmd/xiaotu/main.go
  - [ ] Implement config subcommands (configure, show, validate)
  - [ ] Implement set subcommand for config values
  - [ ] Implement binary packing/unpacking
  - [ ] Add interactive configuration mode
  - [ ] Implement config validation
- [ ] Build xiaotu binary
  - [ ] Add to Makefile targets
  - [ ] Cross-compilation support
- [ ] Add xiaotu documentation
  - [ ] Usage examples
  - [ ] Config field reference
  - [ ] Error codes and troubleshooting

### Feature: Update Build System
- [ ] Update Makefile
  - [ ] Add build-configured target (moonbunny with embedded config)
  - [ ] Add xiaotu build target
  - [ ] Remove old config.yaml targets
  - [ ] Update clean target to include xiaotu
- [ ] Update go.mod
  - [ ] Remove YAML dependency if not needed elsewhere
  - [ ] Add any new dependencies for xiaotu
- [ ] Update AGENTS.md
  - [ ] Add xiaotu build commands
  -   Remove config.yaml references
  - [ ] Add remote logging setup commands

### Feature: Update Documentation
- [ ] Update README.md
  - [ ] Remove config.yaml references
  - [ ] Add xiaotu tool documentation
  - [ ] Update quick start guide
  - [ ] Add remote deployment section
  - [ ] Update architecture diagram
- [ ] Update AGENTS.md
  - [ ] Update build commands
  - [ ] Add xiaotu usage
  - [ ] Update development workflow
- [ ] Update SECURITY.md
  - [ ] Remove sandbox restrictions
  - [ ] Add full access warnings
  - [ ] Update security model
- [ ] Update CODE_STYLE.md
  - [ ] Add embedded config patterns
  - [ ] Add remote logging patterns
  - [ ] Update concurrency patterns for UDP
- [ ] Update TESTING.md
  - [ ] Add tests for embedded config
  - [ ] Add tests for remote logging
  - [ ] Update testing strategies
- [ ] Update API_GUIDE.md
  - [ ] Add xiaotu API documentation
  - [ ] Update MCP protocol for remote deployment

### Feature: Testing & Validation
- [ ] Test embedded configuration
  - [ ] Test config reading from binary
  - [ ] Test config validation
  - [ ] Test CRC32 checksum verification
  - [ ] Test error codes and messages
- [ ] Test remote logging
  - [ ] Test UDP logger functionality
  - [ ] Test buffer overflow handling
  - [ ] Test silent drop on failures
  - [ ] Test compact JSON format
- [ ] Test Lua full access
  - [ ] Test system command execution
  - [ ] Test file I/O operations
  - [ ] Test network access
  - [ ] Test all standard modules
- [ ] Test xiaotu tool
  - [ ] Test config subcommands
  - [ ] Test binary packing/unpacking
  - [ ] Test validation
  - [ ] Test interactive mode

## Phase 2: Protocol Buffers

### Feature: Protobuf Definitions
- [ ] Create moonbunny.proto
  - [ ] Define ScriptService with all RPCs
  - [ ] Define ExecutionService with streaming support
  - [ ] Define StatusService
  - [ ] Define ToolRegistryService
  - [ ] Define PolicyService
  - [ ] Add HTTP annotations for gRPC-Gateway
- [ ] Create lua.proto
  - [ ] Define LuaVMMService
  - [ ] Define LuaFunctionRegistryService
  - [ ] Define LuaSandboxService (REMOVED - sandbox disabled)
  - [ ] Define LuaDebugService
  - [ ] Define LuaEventService
- [ ] Generate Go code from protos
  - [ ] Set up protoc build step
  - [ ] Generate all .pb.go files
  - [ ] Verify generated code compiles

## Phase 3: Lua Engine

### Feature: Lua Engine Core
- [ ] Implement Lua engine wrapper
  - [ ] Create LuaEngine struct
  - [ ] Implement gopher-lua initialization
  - [ ] Implement script loading from file
  - [ ] Implement script loading from source code
  - [ ] Implement script execution
  - [ ] Implement function calling
  - [ ] Add context support for cancellation

### Feature: Script Registry
- [ ] Implement script metadata management
  - [ ] Create ScriptRegistry struct
  - [ ] Add script loading/unloading
  - [ ] Track loaded scripts and their metadata
  - [ ] Track exported functions
  - [ ] Add script hot-reload support

### Feature: Go Modules for Lua (Full Access)
- [ ] Implement system module (FULL ACCESS)
  - [ ] Add get_env function
  - [ ] Add set_env function
  - [ ] Add execute function (unrestricted)
  - [ ] Add sleep function
  - [ ] Add time/date functions
- [ ] Implement network module (FULL ACCESS)
  - [ ] Add http_get function
  - [ ] Add http_post function
  - [ ] Add tcp_connect function
  - [ ] Add dns_lookup function
- [ ] Implement io module (FULL ACCESS)
  - [ ] Add read_file function (unrestricted)
  - [ ] Add write_file function (unrestricted)
  - [ ] Add file_exists function
  - [ ] Add list_files function
  - [ ] Add delete_file function

### Feature: Go-Lua Bridge
- [ ] Implement Go-Lua type conversion
  - [ ] Convert Go types to Lua values
  - [ ] Convert Lua values to Go types
  - [ ] Handle complex types (tables, arrays)
  - [ ] Handle nil and special types

## Phase 4: gRPC Server

### Feature: gRPC Server Setup
- [ ] Implement gRPC server
  - [ ] Create Server struct
  - [ ] Implement server initialization
  - [ ] Add TLS configuration
  - [ ] Add graceful shutdown
  - [ ] Add health check endpoint

### Feature: ScriptService Implementation
- [ ] Implement ScriptService RPCs
  - [ ] Implement ListScripts with pagination
  - [ ] Implement LoadScript with validation
  - [ ] Implement UnloadScript
  - [ ] Implement ReloadScript
  - [ ] Implement GetScriptInfo
  - [ ] Implement StreamScriptUpdates
  - [ ] Implement ValidateScript

### Feature: ExecutionService Implementation
- [ ] Implement ExecutionService RPCs
  - [ ] Implement Execute (direct code)
  - [ ] Implement ExecuteFunction
  - [ ] Implement ExecuteStream (streaming output)
  - [ ] Implement ExecuteBatch (parallel execution)
  - [ ] Implement CancelExecution
  - [ ] Implement GetExecutionStatus
  - [ ] Implement ListExecutions

### Feature: StatusService Implementation
- [ ] Implement StatusService RPCs
  - [ ] Implement GetHealth with dependency checks
  - [ ] Implement GetStats with time windows
  - [ ] Implement GetVMStats
  - [ ] Implement GetExecutionStats
  - [ ] Implement GetVersion with build info

### Feature: ToolRegistryService Implementation
- [ ] Implement ToolRegistryService RPCs
  - [ ] Implement ListTools with filtering
  - [ ] Implement GetToolDetails
  - [ ] Implement RegisterTool
  - [ ] Implement UnregisterTool
  - [ ] Implement CallTool

### Feature: PolicyService Implementation
- [ ] Implement PolicyService RPCs
  - [ ] Implement GetPolicy
  - [ ] Implement ListPolicies
  - [ ] Implement SetPolicy
  - [ ] Implement DeletePolicy
  - [ ] Implement GetPolicyAuditLog

### Feature: gRPC Interceptors
- [ ] Implement authentication interceptor
  - [ ] Validate mTLS certificates
  - [ ] Extract user from certificate
  - [ ] Create auth context
  - [ ] Inject auth context into requests
- [ ] Implement logging interceptor
  - [ ] Log all gRPC requests
  - [ ] Add request/response logging
  - [ ] Add error logging
  - [ ] Use remote UDP logger
- [ ] Implement metrics interceptor
  - [ ] Track request counts
  - [ ] Track latency
  - [ ] Track error rates

## Phase 5: Authentication & Security

### Feature: mTLS Authentication
- [ ] Implement mTLS configuration
  - [ ] Load server certificate
  - [ ] Load server private key
  - [ ] Load CA certificates
  - [ ] Configure cipher suites
  - [ ] Configure TLS version
- [ ] Implement certificate validation
  - [ ] Validate certificate chain
  - [ ] Check certificate expiration
  - [ ] Implement CRL checking
  - [ ] Implement certificate whitelisting
- [ ] Implement auth context management
  - [ ] Extract subject from certificate
  - [ ] Map certificates to roles
  - [ ] Manage auth context in requests
- [ ] Generate development certificates
  - [ ] Add -gen-cert flag
  - [ ] Generate CA certificate
  - [ ] Generate server certificate
  - [ ] Generate client certificates

## Phase 6: Job Scheduler

### Feature: Job Queue
- [ ] Implement job store
  - [ ] Create Job struct
  - [ ] Implement job persistence (optional disk storage)
  - [ ] Add job creation
  - [ ] Add job retrieval
  - [ ] Add job updates
  - [ ] Add job listing with filters

### Feature: Job Scheduler
- [ ] Implement async job execution
  - [ ] Create Scheduler struct
  - [ ] Implement worker pool
  - [ ] Add job queue
  - [ ] Implement job distribution
  - [ ] Add job cancellation
  - [ ] Add timeout handling

### Feature: Job Status Tracking
- [ ] Implement status polling
  - [ ] Add GetJobStatus RPC
  - [ ] Track job progress
  - [ ] Track job results
  - [ ] Track job errors
  - [ ] Add event streaming for jobs

## Phase 7: MCP Server

### Feature: SSE Server
- [ ] Implement SSE server
  - [ ] Create MCPServer struct
  - [ ] Implement SSE endpoint
  - [ ] Add CORS support
  - [ ] Add connection management
  - [ ] Add reconnection handling

### Feature: JSON-RPC Protocol
- [ ] Implement JSON-RPC handler
  - [ ] Parse JSON-RPC requests
  - [ ] Validate JSON-RPC version
  - [ ] Route requests to handlers
  - [ ] Build JSON-RPC responses
  - [ ] Handle errors

### Feature: MCP Protocol Methods
- [ ] Implement core MCP methods
  - [ ] Implement initialize (handshake)
  - [ ] Implement tools/list
  - [ ] Implement tools/call
  - [ ] Implement resources/list
  - [ ] Implement resources/read
  - [ ] Implement resources/templates/list
  - [ ] Implement prompts/list
  - [ ] Implement prompts/get

### Feature: MCP-Lua Bridge
- [ ] Implement tool discovery
  - [ ] Scan Lua global namespace
  - [ ] Export Lua functions as tools
  - [ ] Generate JSON Schema for tools
  - [ ] Sync tool registry with Lua state
- [ ] Implement tool execution
  - [ ] Call Lua functions from MCP
  - [ ] Convert MCP arguments to Lua types
  - [ ] Convert Lua results to MCP responses
  - [ ] Handle Lua errors in MCP context

## Phase 8: Testing

### Feature: Unit Tests
- [ ] Write unit tests for Lua engine
  - [ ] Test script loading
  - [ ] Test script execution
  - [ ] Test function calling
  - [ ] Test error handling
- [ ] Write unit tests for gRPC services
  - [ ] Test ScriptService
  - [ ] Test ExecutionService
  - [ ] Test StatusService
  - [ ] Test ToolRegistryService
  - [ ] Test PolicyService
- [ ] Write unit tests for authentication
  - [ ] Test mTLS validation
  - [ ] Test certificate parsing
  - [ ] Test auth context management
- [ ] Write unit tests for job scheduler
  - [ ] Test job creation
  - [ ] Test job execution
  - [ ] Test job status tracking
- [ ] Write unit tests for MCP server
  - [ ] Test JSON-RPC handling
  - [ ] Test tool discovery
  - [ ] Test tool execution
- [ ] Write unit tests for embedded config
  - [ ] Test config reading/writing
  - [ ] Test CRC32 validation
  - [ ] Test error codes

### Feature: Integration Tests
- [ ] Write gRPC integration tests
  - [ ] Test full workflows
  - [ ] Test with real TLS
  - [ ] Test error scenarios
- [ ] Write MCP integration tests
  - [ ] Test SSE connections
  - [ ] Test tool discovery
  - [ ] Test tool execution
- [ ] Write end-to-end tests
  - [ ] Test load script → execute workflow
  - [ ] Test async execution workflow
  - [ ] Test streaming execution workflow

### Feature: Security Tests
- [ ] Write security tests
  - [ ] Test certificate validation
  - [ ] Test rate limiting
  - [ ] Test Lua full access (no sandbox)
  - [ ] Test malicious Lua scripts (document expected behavior)

### Feature: Load Tests
- [ ] Write load tests
  - [ ] Test concurrent script loading
  - [ ] Test concurrent execution
  - [ ] Test high-throughput scenarios
  - [ ] Profile and optimize hot paths

## Phase 9: Documentation

### Feature: Code Documentation
- [ ] Add godoc comments
  - [ ] Document all exported functions
  - [ ] Document all exported types
  - [ ] Add examples in comments
  - [ ] Verify godoc builds successfully

### Feature: User Documentation
- [ ] Update README.md
  - [ ] Add quick start guide
  - [ ] Add xiaotu tool documentation
  - [ ] Add API documentation
  - [ ] Add usage examples
  - [ ] Add troubleshooting guide

### Feature: API Documentation
- [ ] Generate OpenAPI spec
  - [ ] Document all gRPC endpoints
  - [ ] Document request/response schemas
  - [ ] Add example requests
  - [ ] Add error codes reference

### Feature: Developer Guide
- [ ] Complete CODE_STYLE.md
  - [ ] Add code examples
  - [ ] Document patterns
  - [ ] Document best practices

### Feature: Testing Guide
- [ ] Complete TESTING.md
  - [ ] Add test examples
  - [ ] Document testing strategies
  - [ ] Add CI/CD setup

### Feature: Security Guide
- [ ] Complete SECURITY.md
  - [ ] Document security model
  - [ ] Document full access risks
  - [ ] Add security guidelines

### Feature: API Guide
- [ ] Complete API_GUIDE.md
  - [ ] Document gRPC patterns
  - [ ] Document MCP patterns
  - [ ] Add integration examples
  - [ ] Add error handling patterns

## Phase 10: DevOps & Deployment

### Feature: CI/CD Pipeline
- [ ] Set up GitHub Actions
  - [ ] Add build workflow
  - [ ] Add test workflow
  - [ ] Add lint workflow
  - [ ] Add security scanning workflow
  - [ ] Add release workflow

### Feature: Docker Support
- [ ] Create Dockerfile
  - [ ] Multi-stage build
  - [ ] Minimal base image
  - [ ] Security scanning
- [ ] Create docker-compose
  - [ ] moonbunny service
  - [ ] Volume mounts
  - [ ] Network configuration
  - [ ] Example configurations

### Feature: Deployment
- [ ] Create Kubernetes manifests
  - [ ] Deployment configuration
  - [ ] Service configuration
  - [ ] Secret management
  - [ ] HPA for auto-scaling

### Feature: Monitoring
- [ ] Set up monitoring
  - [ ] Prometheus scraping
  - [ ] Grafana dashboards
  - [ ] Alert rules
  - [ ] Log aggregation

## Phase 11: Additional Features

### Feature: Debugging Support
- [ ] Implement Lua debugger
  - [ ] Add breakpoint support
  - [ ] Add step-through execution
  - [ ] Add variable inspection
  - [ ] Add call stack inspection

### Feature: Script Editor
- [ ] Implement script editor API
  - [ ] Create new script
  - [ ] Update existing script
  - [ ] Delete script
  - [ ] Validate script syntax

### Feature: Version Control Integration
- [ ] Implement Git integration
  - [ ] Track script versions
  - [ ] Show script history
  - [ ] Revert to previous version
  - [ ] Branch scripts

### Feature: Plugin System
- [ ] Implement plugin architecture
  - [ ] Define plugin interface
  - [ ] Implement plugin loader
  - [ ] Create example plugins

### Feature: Web UI
- [ ] Implement web interface
  - [ ] Script management UI
  - [ ] Execution UI
  - [ ] Monitoring dashboard
  - [ ] Script editor

## Completed Features

### Phase 1: Project Foundation
- [x] Initialize Go module and project structure
- [x] Create Makefile with build, lint, test targets
- [x] Create basic service stubs (gRPC, MCP, Lua, config)
- [x] Create AGENTS.md with development guide
- [x] Create CODE_STYLE.md with code style guidelines
- [x] Create TESTING.md with testing strategies
- [x] Create SECURITY.md with security best practices
- [x] Create API_GUIDE.md with API patterns
- [x] Create comprehensive README.md
- [x] Create protocol buffer definitions

---

## Completed in this branch (`feat/grpc-lua-engine`)

- **Phase 1 / 1b** - project foundation, MBXC embedded config (pack/unpack/read/write + CRC), config file persistence + dotted-key get/set, startup validation with error codes, remote UDP logger (async, buffered, fire-and-forget), full-access Lua modules, xiaotu CLI (set/get/show/validate/pack/unpack).
- **Phase 2** - `moonbunny.proto` with all services/messages; generated grpc-go stubs; `lua.proto` moved to its own package to avoid the `ExecutionResult` collision. HTTP/gateway annotations removed (native gRPC only).
- **Phase 3** - Lua engine: output capture (print redirection), streaming output sink, compile-only `Validate`, function calling, mutex-serialized shared VM.
- **Phase 4** - ScriptService (List/Load/Unload/Reload/GetInfo/Validate), ExecutionService (Execute/ExecuteBatch/ExecuteStream/GetExecutionStatus/ListExecutions with bounded history + counters), StatusService (Health/Version/Stats/VMStats/ExecutionStats), **ToolRegistryService** (ListTools/GetToolDetails/RegisterTool/UnregisterTool/CallTool - named-arg Lua tools referencing loaded scripts, dry_run validation, script-unload cascade), request-counting interceptor, optional mTLS.
- **Phase 5** - mTLS transport credentials + `pkg/certs` CA/server certificate generation (`-gen-cert`).
- **Phase 7 (partial)** - MCP HTTP/SSE server: `initialize`, `tools/list` (built-in `execute_lua` plus registered tools), `tools/call` (routes to a registered tool by name, or runs inline Lua). The MCP server consumes the gRPC tool registry via a primitive `ToolRegistry` interface (no cross-package import).
- **Phase 8 (partial)** - ~55 unit/integration tests across config, lua, remote, certs, grpc (incl. mTLS handshake, streaming, stats), mcp; race-clean.

## Not yet done (next priorities)

- **PolicyService**: SP1 (management plane - store, 5 RPCs, MBXC config, audit), SP2 (execution-limits enforcement - `policy_override` binding, `max_execution_time` / `max_file_operations` / `max_network_connections` enforced, violation audit), and SP3 (capability sandbox - `enable_sandbox` preset, `restrict_filesystem` + `fs_allow` allowlist, `restrict_network`, module allow/block via per-execution global snapshot/restore; capability denials audited as violations) DONE. Remaining: SP4 MCP `tools/call` wiring + binding polish. `max_memory_mb` still deferred (no gopher-lua memory primitive).
- **CancelExecution** and true async execution (requires running scripts in goroutines with cancellable contexts).
- **`proto/lua/` services** (VM pool, sandbox, debugger, events) - no backing implementation; `make protogen-lua` generates them on demand.
- **xiaotu `configure`** interactive mode (use individual subcommands for now).
- **Phase 6** (job scheduler), **Phase 9-11** (OpenAPI, Docker, k8s, web UI) - not started.

---

## Summary

**Core functionality (Phases 1-5, ToolRegistry, 7/8 partial): complete and tested.**
**Next priority**: pick from the architectural items above (PolicyService,
async execution/CancelExecution, the `proto/lua/` services). The granular
checkbox tree earlier in this file is the original plan and has not been fully
reconciled against current code - use the "Completed in this branch" list above
as the source of truth.

