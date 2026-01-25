# Moonbunny Development Plan

This document tracks features to implement and their subtasks. Mark items as done when completed.

## Phase 1: Project Foundation

### Feature: Project Structure & Build System
- [ ] Initialize Go module and project structure
  - [ ] Create directory structure (cmd/, pkg/, proto/, scripts/, config/, docs/)
  - [ ] Set up go.mod with dependencies
  - [ ] Create Makefile with build, lint, test targets
  - [ ] Set up pre-commit hooks

### Feature: Configuration System
- [ ] Implement configuration loader
  - [ ] Define Config struct with all sections
  - [ ] Add YAML parsing support
  - [ ] Add environment variable overrides
  - [ ] Add configuration validation
  - [ ] Create default configuration file

### Feature: Logging & Monitoring
- [ ] Implement structured logging
  - [ ] Set up zap logger
  - [ ] Add log levels (debug, info, warn, error)
  - [ ] Add log rotation support
  - [ ] Add structured fields (request_id, user_id, etc.)
- [ ] Implement metrics collection
  - [ ] Set up Prometheus metrics
  - [ ] Add gRPC request counters
  - [ ] Add execution duration histogram
  - [ ] Add resource usage gauges
  - [ ] Create /metrics endpoint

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
  - [ ] Define LuaSandboxService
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

### Feature: Lua Sandbox
- [ ] Implement Lua sandbox
  - [ ] Create SandboxConfig struct
  - [ ] Implement module whitelisting
  - [ ] Implement module blacklisting
  - [ ] Implement function restrictions
  - [ ] Add resource limits (memory, time, ops)
  - [ ] Add filesystem restrictions
  - [ ] Add network restrictions
  - [ ] Implement violation tracking

### Feature: Go Modules for Lua
- [ ] Implement system module
  - [ ] Add get_env function
  - [ ] Add set_env function
  - [ ] Add execute function (restricted)
  - [ ] Add sleep function
  - [ ] Add time/date functions
- [ ] Implement network module
  - [ ] Add http_get function
  - [ ] Add http_post function
  - [ ] Add tcp_connect function
  - [ ] Add dns_lookup function
- [ ] Implement io module
  - [ ] Add read_file function (restricted)
  - [ ] Add write_file function (blocked by default)
  - [ ] Add file_exists function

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
  - [ ] Test path traversal prevention
  - [ ] Test sandbox violations
  - [ ] Test certificate validation
  - [ ] Test rate limiting
  - [ ] Test malicious Lua scripts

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
  - [ ] Add API documentation
  - [ ] Add configuration reference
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
  - [ ] Document threat analysis
  - [ ] Add security guidelines
  - [ ] Add compliance information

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
  - [ ] ConfigMap for configuration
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
  - [ ] Add plugin sandboxing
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
- [x] Create AGENTS.md with development guide
- [x] Create CODE_STYLE.md with code style guidelines
- [x] Create TESTING.md with testing strategies
- [x] Create SECURITY.md with security best practices
- [x] Create API_GUIDE.md with API patterns
- [x] Create comprehensive README.md
- [x] Create protocol buffer definitions

### Documentation
- [x] Create AGENTS.md (130 lines) with build/lint/test commands
- [x] Create CODE_STYLE.md (385 lines) with complete style guidelines
- [x] Create TESTING.md (453 lines) with testing strategies
- [x] Create SECURITY.md (588 lines) with security best practices
- [x] Create API_GUIDE.md (615 lines) with API patterns
- [x] Create README.md (19,021 bytes) with project overview

---

## Summary

**Total Features**: 11 major phases
**Total Subtasks**: 200+ individual tasks
**Current Progress**: Phase 1 (Documentation) - Completed

**Next Priority**: Phase 2 (Protocol Buffers) and Phase 3 (Lua Engine Core)

**Estimated Effort**:
- Phase 1: ✅ Complete
- Phase 2: 3-5 days
- Phase 3: 1-2 weeks
- Phase 4: 2-3 weeks
- Phase 5: 1 week
- Phase 6: 1 week
- Phase 7: 2 weeks
- Phase 8: 1-2 weeks
- Phase 9: 3-5 days
- Phase 10: 3-5 days
- Phase 11: Future enhancements

**Total Estimated Time**: 6-10 weeks for core functionality