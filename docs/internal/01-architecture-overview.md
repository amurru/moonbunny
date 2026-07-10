# Moonbunny Architecture Document

## Table of Contents
- [1. Overview](#1-overview)
- [2. System Architecture](#2-system-architecture)
- [3. Component Details](#3-component-details)
- [4. Data Flows](#4-data-flows)
- [5. Concurrency Model](#5-concurrency-model)
- [6. Security Model](#6-security-model)
- [7. Communication Protocols](#7-communication-protocols)
- [8. Deployment Architecture](#8-deployment-architecture)

---

## 1. Overview

### 1.1 Purpose
Moonbunny is a Go-based intelligence security spearhead tool that provides:
- Dynamic Lua script execution sandbox
- gRPC-based API for script management and execution
- Model Context Protocol (MCP) interface for AI agent control
- Secure, extensible platform for security operations

### 1.2 Key Design Principles
1. **Security First**: All execution is sandboxed with strict policies
2. **Extensibility**: Easy addition of new security tools via Lua scripts
3. **Performance**: gRPC for high-throughput operations
4. **Observability**: Comprehensive logging and metrics
5. **Resilience**: Graceful error handling and recovery

### 1.3 Technology Stack
- **Language**: Go 1.25.4
- **Lua Runtime**: gopher-lua (pure Go, no CGO)
- **RPC**: gRPC with Protocol Buffers
- **MCP Interface**: Server-Sent Events (SSE)
- **Security**: TLS/mTLS, JWT authentication

---

## 2. System Architecture

### 2.1 High-Level Architecture

```
┌─────────────────────────────────────────────────────────────────┐
│                         Moonbunny Server                        │
├─────────────────────────────────────────────────────────────────┤
│                                                                  │
│  ┌──────────────┐  ┌──────────────┐  ┌──────────────┐         │
│  │  gRPC Server │  │  MCP Server  │  │  HTTP/Health │         │
│  │   (TLS/mTLS) │  │    (SSE)     │  │   Endpoint   │         │
│  └──────┬───────┘  └──────┬───────┘  └──────┬───────┘         │
│         │                 │                 │                 │
│         └─────────────────┼─────────────────┘                 │
│                           │                                   │
│                  ┌────────▼─────────┐                        │
│                  │  Request Router  │                        │
│                  │  & Orchestrator  │                        │
│                  └────────┬─────────┘                        │
│                           │                                   │
│         ┌─────────────────┼─────────────────┐                 │
│         │                 │                 │                 │
│  ┌──────▼───────┐  ┌──────▼───────┐  ┌──────▼───────┐        │
│  │ Lua Engine   │  │ Security     │  │ Tool         │        │
│  │ Manager      │  │ Policy       │  │ Registry     │        │
│  │              │  │ Engine       │  │              │        │
│  │  ┌────────┐  │  │              │  │              │        │
│  │  │VM Pool │  │  └──────────────┘  └──────────────┘        │
│  │  │        │  │                                            │
│  │  │ VM-1   │◄─┼─► Lua Script Store                        │
│  │  │ VM-2   │◄─┼─► (Disk/Memory)                            │
│  │  │ VM-N   │  │                                            │
│  │  └────────┘  │                                            │
│  └──────────────┘                                            │
│                           │                                   │
│                  ┌────────▼─────────┐                        │
│                  │  Event Bus &     │                        │
│                  │  Metrics Exporter │                        │
│                  └──────────────────┘                        │
└─────────────────────────────────────────────────────────────────┘
                            │
          ┌─────────────────┼─────────────────┐
          │                 │                 │
    ┌─────▼─────┐    ┌──────▼──────┐   ┌──────▼──────┐
    │   Clients │    │ AI Agents   │   │ Monitoring  │
    │  (gRPC)   │    │   (MCP)     │   │  Systems    │
    └───────────┘    └─────────────┘   └─────────────┘
```

### 2.2 Layered Architecture

```
┌─────────────────────────────────────────────────────────────┐
│                    Presentation Layer                        │
│  ┌──────────────┐  ┌──────────────┐  ┌──────────────────┐   │
│  │ gRPC Gateway │  │ MCP Gateway  │  │ Health/Metrics   │   │
│  └──────────────┘  └──────────────┘  └──────────────────┘   │
└─────────────────────────────────────────────────────────────┘
                            ↓
┌─────────────────────────────────────────────────────────────┐
│                     Service Layer                           │
│  ┌──────────────┐  ┌──────────────┐  ┌──────────────────┐   │
│  │ Script Svc   │  │ Execution    │  │ Status/Health    │   │
│  │              │  │ Service      │  │ Service          │   │
│  └──────────────┘  └──────────────┘  └──────────────────┘   │
│  ┌──────────────┐  ┌──────────────┐                         │
│  │ Tool         │  │ Policy       │                         │
│  │ Manager      │  │ Enforcer     │                         │
│  └──────────────┘  └──────────────┘                         │
└─────────────────────────────────────────────────────────────┘
                            ↓
┌─────────────────────────────────────────────────────────────┐
│                    Core Engine Layer                         │
│  ┌──────────────┐  ┌──────────────┐  ┌──────────────────┐   │
│  │ Lua VM Pool  │  │ Sandbox      │  │ Script Loader     │   │
│  │              │  │ Manager      │  │                  │   │
│  └──────────────┘  └──────────────┘  └──────────────────┘   │
│  ┌──────────────┐  ┌──────────────┐                         │
│  │ Resource     │  │ Execution    │                         │
│  │ Monitor      │  │ Tracker      │                         │
│  └──────────────┘  └──────────────┘                         │
└─────────────────────────────────────────────────────────────┘
                            ↓
┌─────────────────────────────────────────────────────────────┐
│                     Data Layer                              │
│  ┌──────────────┐  ┌──────────────┐  ┌──────────────────┐   │
│  │ Script Store │  │ Config Store │  │ Event Log        │   │
│  │ (File/DB)    │  │ (YAML/JSON)  │  │                  │   │
│  └──────────────┘  └──────────────┘  └──────────────────┘   │
└─────────────────────────────────────────────────────────────┘
```

### 2.3 Component Interaction Diagram

```
                    ┌─────────────────┐
                    │   AI Agent      │
                    │   (MCP Client)  │
                    └────────┬────────┘
                             │ SSE Connection
                             ▼
┌──────────────┐      ┌─────────────────┐      ┌──────────────┐
│ gRPC Client  │      │   MCP Gateway   │      │ Health Client│
└──────┬───────┘      └────────┬────────┘      └──────┬───────┘
       │                       │                     │
       │ gRPC/Protobuf         │ JSON-RPC/SSE        │ HTTP
       ▼                       ▼                     ▼
┌─────────────────────────────────────────────────────────────┐
│                    API Gateway Layer                         │
│  ┌────────────────────────────────────────────────────────┐ │
│  │           Auth & Rate Limiting Middleware              │ │
│  └────────────────────┬───────────────────────────────────┘ │
└───────────────────────┼─────────────────────────────────────┘
                        │
┌───────────────────────▼─────────────────────────────────────┐
│                   Service Layer                             │
│  ┌──────────────┐  ┌──────────────┐  ┌──────────────────┐  │
│  │ Script       │──►│ Tool         │──►│ Function         │  │
│  │ Service      │  │ Registry     │  │ Bridge           │  │
│  └──────┬───────┘  └──────┬───────┘  └────────┬─────────┘  │
│         │                 │                    │             │
│  ┌──────▼───────┐  ┌──────▼───────┐  ┌────────▼────────┐   │
│  │ Execution    │──►│ Policy       │──►│ Sandbox         │   │
│  │ Service      │  │ Enforcer     │  │ Manager         │   │
│  └──────┬───────┘  └──────────────┘  └────────┬────────┘   │
│         │                                       │            │
└─────────┼───────────────────────────────────────┼──────────┘
          │                                       │
          ▼                                       ▼
┌────────────────────────────┐  ┌────────────────────────────┐
│      Lua Engine Layer      │  │     Security Layer          │
│  ┌──────────────────────┐  │  │  ┌──────────────────────┐  │
│  │   Lua VM Pool         │  │  │  │  Resource Quotas     │  │
│  │   - Get/Release VM    │  │  │  │  - Memory limits     │  │
│  │   - Execute script    │  │  │  │  - CPU time limits   │  │
│  │   - Cleanup VM        │  │  │  │  │  - File access      │  │
│  └──────────────────────┘  │  │  └──────────────────────┘  │
│  ┌──────────────────────┐  │  │  ┌──────────────────────┐  │
│  │   Script Loader      │  │  │  │  Auth Providers      │  │
│  │   - Parse scripts    │  │  │  │  - JWT               │  │
│  │   - Validate syntax  │  │  │  │  - mTLS              │  │
│  │   - Cache compiled   │  │  │  │  - API Keys          │  │
│  └──────────────────────┘  │  │  └──────────────────────┘  │
└────────────────────────────┘  └────────────────────────────┘
```

---

## 3. Component Details

### 3.1 Lua Engine Layer

#### 3.1.1 Lua VM Pool Manager
**Responsibilities**:
- Manage a pool of reusable Lua VM instances
- Allocate VMs on demand with timeout
- Clean up and reset VM state after use
- Track VM usage statistics

**Key Interfaces**:
```go
type VMPool interface {
    Acquire(ctx context.Context) (*lua.LState, error)
    Release(vm *lua.LState) error
    GetStats() PoolStats
    Resize(size int) error
}

type PoolStats struct {
    Total       int32
    Available   int32
    InUse       int32
    WaitTime    time.Duration
    AvgExecTime time.Duration
}
```

**Configuration**:
```yaml
vm_pool:
  min_size: 2
  max_size: 50
  idle_timeout: 300s
  max_lifetime: 3600s
  acquire_timeout: 30s
```

#### 3.1.2 Script Loader
**Responsibilities**:
- Load Lua scripts from filesystem or memory
- Parse and validate Lua syntax
- Cache compiled bytecode for performance
- Handle script dependencies

**Key Interfaces**:
```go
type ScriptLoader interface {
    Load(name string) (*Script, error)
    LoadSource(name, source string) (*Script, error)
    Unload(name string) error
    List() []string
    Reload(name string) error
}

type Script struct {
    Name      string
    Source    string
    Bytecode  []byte
    Metadata  ScriptMetadata
    LoadedAt  time.Time
    Hash      string
}
```

#### 3.1.3 Function Registry
**Responsibilities**:
- Register Go functions as Lua modules
- Maintain function metadata
- Support function discovery
- Handle function versioning

**Key Interfaces**:
```go
type FunctionRegistry interface {
    RegisterModule(name string, module LuaModule) error
    RegisterFunction(module, name string, fn LuaFunction) error
    GetFunction(module, name string) (LuaFunction, error)
    ListFunctions() []FunctionInfo
    ListModules() []ModuleInfo
}

type LuaModule map[string]LuaFunction
type LuaFunction func(L *lua.LState) int
```

### 3.2 gRPC Service Layer

#### 3.2.1 Script Service
**Endpoints**:
- `ListScripts`: List all available scripts with metadata
- `LoadScript`: Load a new script into memory
- `UnloadScript`: Unload a script from memory
- `ReloadScript`: Reload a script (hot reload)
- `GetScriptInfo`: Get detailed script metadata
- `StreamScriptUpdates`: Subscribe to script changes

#### 3.2.2 Execution Service
**Endpoints**:
- `Execute`: Execute a Lua script or function
- `ExecuteStream`: Stream execution output in real-time
- `ExecuteBatch`: Execute multiple scripts in parallel
- `CancelExecution`: Cancel a running execution
- `GetExecutionStatus`: Check execution status

#### 3.2.3 Status Service
**Endpoints**:
- `GetHealth`: Server health check
- `GetStats`: Server statistics
- `GetVMStats`: VM pool statistics
- `GetExecutionStats`: Execution metrics

### 3.3 MCP Server Layer

#### 3.3.1 SSE Gateway
**Responsibilities**:
- Accept SSE connections from AI agents
- Maintain connection lifecycle
- Handle reconnection logic
- Map JSON-RPC requests to internal services

**Key Interfaces**:
```go
type SSEGateway interface {
    ServeHTTP(w http.ResponseWriter, r *http.Request)
    Broadcast(event *SSEEvent)
    SendToClient(clientID string, event *SSEEvent) error
    DisconnectClient(clientID string) error
}

type SSEEvent struct {
    ID      string
    Event   string // message, tool_call, tool_response, error
    Data    []byte
    Retry   int
}
```

#### 3.3.2 Tool Registry & Bridge
**Responsibilities**:
- Discover Lua functions that can be exposed as MCP tools
- Register tools with MCP protocol
- Bridge JSON-RPC requests to Lua function calls
- Handle tool execution and responses

**Key Interfaces**:
```go
type ToolRegistry interface {
    RegisterTool(tool *MCPTool) error
    UnregisterTool(name string) error
    ListTools() []*MCPTool
    ExecuteTool(ctx context.Context, name string, args map[string]interface{}) (interface{}, error)
}

type MCPTool struct {
    Name        string
    Description string
    InputSchema json.RawMessage // JSON Schema
    Function    LuaFunctionReference
    Metadata    ToolMetadata
}
```

### 3.4 Security Layer

#### 3.4.1 Sandbox Manager
**Responsibilities**:
- Restrict Lua VM access to dangerous functions
- Enforce execution time limits
- Monitor resource usage
- Kill runaway scripts

**Key Interfaces**:
```go
type SandboxManager interface {
    ApplyPolicy(vm *lua.LState, policy *SecurityPolicy) error
    EnforceLimits(ctx context.Context, vm *lua.LState) error
    ViolationDetected(vm *lua.LState, violation PolicyViolation)
    GetMetrics() SandboxMetrics
}

type SecurityPolicy struct {
    AllowedModules    []string
    BlockedModules    []string
    MaxExecutionTime  time.Duration
    MaxMemoryMB       int
    MaxFileOperations int
    NetworkAccess     bool
}
```

#### 3.4.2 Policy Engine
**Responsibilities**:
- Load and validate security policies
- Apply policies to script execution
- Audit policy violations
- Generate compliance reports

**Key Interfaces**:
```go
type PolicyEngine interface {
    LoadPolicy(policyPath string) (*SecurityPolicy, error)
    EvaluateScript(script *Script) (PolicyResult, error)
    UpdatePolicy(policy *SecurityPolicy) error
    AuditLog() []PolicyViolation
}
```

### 3.5 Auth & Authorization Layer

#### 3.5.1 Authentication
**Supported Methods**:
- JWT tokens (bearer auth)
- mTLS certificates
- API keys
- Basic auth (for development only)

#### 3.5.2 Authorization
**Model**:
- Role-Based Access Control (RBAC)
- Permissions: read, write, execute, admin
- Resource-level permissions (script-specific)

**Roles**:
- `admin`: Full access
- `operator`: Can execute scripts, read status
- `developer`: Can load/unload scripts, execute
- `read-only`: Read-only access

---

## 4. Data Flows

### 4.1 Script Execution Flow

```
┌──────────┐
│  Client  │
└────┬─────┘
     │ Execute("scanner.lua", {target: "192.168.1.1"})
     │ gRPC Request
     ▼
┌─────────────────────────┐
│   gRPC Gateway          │
│   - Auth Middleware     │
│   - Logging Middleware  │
└────┬────────────────────┘
     │
     ▼
┌─────────────────────────┐
│  Execution Service      │
│  - Validate request     │
│  - Check permissions    │
└────┬────────────────────┘
     │
     ▼
┌─────────────────────────┐
│  Policy Engine          │
│  - Apply security policy │
│  - Check resource quotas │
└────┬────────────────────┘
     │
     ▼
┌─────────────────────────┐
│  Lua VM Pool Manager    │
│  - Acquire VM           │
└────┬────────────────────┘
     │
     ▼
┌─────────────────────────┐
│  Sandbox Manager        │
│  - Apply restrictions   │
│  - Start monitoring     │
└────┬────────────────────┘
     │
     ▼
┌─────────────────────────┐
│  Script Loader          │
│  - Load "scanner.lua"   │
│  - Cache if needed      │
└────┬────────────────────┘
     │
     ▼
┌─────────────────────────┐
│  Lua VM                 │
│  - Execute script       │
│  - Return results       │
└────┬────────────────────┘
     │
     ▼
┌─────────────────────────┐
│  Resource Monitor       │
│  - Check limits         │
│  - Cleanup              │
└────┬────────────────────┘
     │
     ▼
┌─────────────────────────┐
│  Response Formatting    │
│  - Serialize results    │
└────┬────────────────────┘
     │
     ▼
┌──────────┐
│  Client  │ (gRPC Response)
└──────────┘
```

### 4.2 MCP Tool Discovery Flow

```
┌──────────┐
│ AI Agent │
└────┬─────┘
     │ SSE Connect
     ▼
┌─────────────────────────┐
│  MCP Gateway (SSE)      │
└────┬────────────────────┘
     │
     ▼ JSON-RPC: tools/list
┌─────────────────────────┐
│  Tool Registry          │
│  - Scan Lua modules     │
│  - Extract functions    │
│  - Build tool list      │
└────┬────────────────────┘
     │
     ▼
┌─────────────────────────┐
│  Function Bridge        │
│  - Convert Lua->JSON    │
│  - Generate schemas    │
└────┬────────────────────┘
     │
     ▼ JSON-RPC Response: tools/list
┌──────────┐
│ AI Agent │ (Receives tool list)
└──────────┘
```

### 4.3 MCP Tool Execution Flow

```
┌──────────┐
│ AI Agent │
└────┬─────┘
     │ JSON-RPC: tools/call
     │ {name: "port_scan", arguments: {...}}
     ▼
┌─────────────────────────┐
│  MCP Gateway (SSE)      │
└────┬────────────────────┘
     │
     ▼
┌─────────────────────────┐
│  Tool Registry          │
│  - Validate tool name   │
│  - Parse arguments     │
└────┬────────────────────┘
     │
     ▼
┌─────────────────────────┐
│  Function Bridge        │
│  - Convert JSON->Lua   │
│  - Call Lua function   │
└────┬────────────────────┘
     │
     ▼
┌─────────────────────────┐
│  Lua VM Pool            │
│  - Acquire VM           │
│  - Execute function     │
└────┬────────────────────┘
     │
     ▼
┌─────────────────────────┐
│  Sandbox Manager        │
│  - Enforce policies     │
└────┬────────────────────┘
     │
     ▼
┌─────────────────────────┐
│  Response Bridge        │
│  - Convert Lua->JSON   │
└────┬────────────────────┘
     │
     ▼ SSE Event
┌──────────┐
│ AI Agent │ (Receives result)
└──────────┘
```

---

## 5. Concurrency Model

### 5.1 Lua VM Concurrency
- **Pool-based**: Multiple VMs for parallel execution
- **Isolation**: Each VM is independent (no shared state)
- **Lock-free**: Use Go channels for VM acquisition/release

### 5.2 Request Handling
- **gRPC**: Uses goroutine per request (gRPC default)
- **MCP SSE**: Persistent goroutine per connection
- **Worker Pools**: Background tasks (cleanup, monitoring)

### 5.3 Synchronization Strategy
```go
// VM Pool uses channels for lock-free operations
type vmPool struct {
    vms        chan *lua.LState
    active     sync.Map  // Track active VMs
    stats      *PoolStats
    statsMutex sync.RWMutex
}

// Script registry uses RWMutex for read-heavy workloads
type scriptRegistry struct {
    scripts sync.Map  // map[string]*Script
    mutex   sync.RWMutex
}
```

### 5.4 Context Propagation
- All operations accept `context.Context`
- Support cancellation and timeouts
- Propagate trace IDs across components

---

## 6. Security Model

### 6.1 Threat Model

| Threat | Impact | Mitigation |
|--------|--------|------------|
| Code injection in scripts | Critical | Script validation, sandbox |
| Resource exhaustion (CPU/memory) | High | Quotas, limits, monitoring |
| Unauthorized access | High | Auth, RBAC, TLS |
| Script signature bypass | Medium | Script signing (optional) |
| Network attacks | Medium | Network restrictions, firewall |
| Data exfiltration | Medium | Sandboxing, logging |

### 6.2 Sandbox Design

**Allowed Modules (Whitelist)**:
- `string`, `table`, `math`, `os.clock`, `os.difftime`
- Custom modules: `http`, `crypto`, `system` (restricted)

**Blocked Modules**:
- `os.execute`, `os.remove`, `os.rename`
- `io.open`, `package.loadlib`
- `debug` library

**Custom Restrictions**:
- No direct filesystem access (use wrapped APIs)
- Network access controlled by policy
- CPU/memory quotas per execution
- Execution time limits with automatic kill

### 6.3 Authentication Flow

#### 6.3.1 JWT Authentication
```
1. Client obtains JWT from identity provider
2. Client includes JWT in Authorization header: "Bearer <token>"
3. Server validates JWT signature and claims
4. Server extracts user identity and roles
5. Server grants/ denies access based on RBAC
```

#### 6.3.2 mTLS Authentication
```
1. Client presents certificate during TLS handshake
2. Server validates certificate chain
3. Server extracts subject/identity from cert
4. Server grants/ denies access based on cert mapping
```

### 6.4 Authorization Matrix

| Resource | Admin | Operator | Developer | Read-Only |
|----------|-------|----------|-----------|-----------|
| List scripts | ✓ | ✓ | ✓ | ✓ |
| Load script | ✓ | ✗ | ✓ | ✗ |
| Unload script | ✓ | ✗ | ✓ | ✗ |
| Execute script | ✓ | ✓ | ✓ | ✗ |
| Modify scripts | ✓ | ✗ | ✓ | ✗ |
| View logs | ✓ | ✓ | ✓ | ✓ |
| Manage users | ✓ | ✗ | ✗ | ✗ |
| System config | ✓ | ✗ | ✗ | ✗ |

---

## 7. Communication Protocols

### 7.1 gRPC Protocol

**Connection**:
- Transport: HTTP/2 over TLS
- Serialization: Protocol Buffers v3
- Compression: gzip (optional)

**Service Definition**:
```protobuf
service ScriptService {
  rpc ListScripts(ListScriptsRequest) returns (ListScriptsResponse);
  rpc LoadScript(LoadScriptRequest) returns (LoadScriptResponse);
  rpc UnloadScript(UnloadScriptRequest) returns (UnloadScriptResponse);
  rpc ReloadScript(ReloadScriptRequest) returns (ReloadScriptResponse);
}

service ExecutionService {
  rpc Execute(ExecuteRequest) returns (ExecuteResponse);
  rpc ExecuteStream(ExecuteRequest) returns (stream ExecuteStreamResponse);
  rpc CancelExecution(CancelExecutionRequest) returns (CancelExecutionResponse);
}

service StatusService {
  rpc GetHealth(HealthRequest) returns (HealthResponse);
  rpc GetStats(StatsRequest) returns (StatsResponse);
}
```

### 7.2 MCP Protocol (SSE + JSON-RPC)

**SSE Event Format**:
```
event: message
id: 12345
data: {"jsonrpc":"2.0","method":"tools/list","params":{},"id":1}
```

**JSON-RPC Methods**:
- `tools/list`: List available tools
- `tools/call`: Execute a tool
- `tools/cancel`: Cancel tool execution
- `notifications/error`: Error notifications

**Tool Schema**:
```json
{
  "name": "port_scan",
  "description": "Scan for open ports on a target",
  "inputSchema": {
    "type": "object",
    "properties": {
      "target": {"type": "string"},
      "ports": {"type": "string", "default": "1-1024"}
    },
    "required": ["target"]
  }
}
```

### 7.3 HTTP/REST (Health/Debug)

**Endpoints**:
- `GET /healthz`: Health check
- `GET /metrics`: Prometheus metrics
- `GET /debug/pprof/*`: pprof endpoints (dev only)

---

## 8. Deployment Architecture

### 8.1 Standalone Deployment

```
┌─────────────────────────────────┐
│         moonbunny Server         │
│  ┌─────────────────────────────┐│
│  │  Go Binary                  ││
│  │  - Embedded Lua VMs         ││
│  │  - gRPC Server (port: 50051)││
│  │  - MCP Server (port: 8080)  ││
│  │  - HTTP/Health (port: 8081) ││
│  └─────────────────────────────┘│
│  ┌─────────────────────────────┐│
│  │  Configuration              ││
│  │  - config.yaml              ││
│  │  - scripts/                 ││
│  │  - policies/                ││
│  └─────────────────────────────┘│
└─────────────────────────────────┘
```

### 8.2 Containerized Deployment

```yaml
version: '3.8'
services:
  moonbunny:
    image: shodow/moonbunny:latest
    ports:
      - "50051:50051"  # gRPC
      - "8080:8080"    # MCP
      - "8081:8081"    # Health
    volumes:
      - ./config:/app/config
      - ./scripts:/app/scripts
      - ./policies:/app/policies
    environment:
      - MOONBUNNY_CONFIG=/app/config/config.yaml
      - MOONBUNNY_LOG_LEVEL=info
    restart: unless-stopped
```

### 8.3 High Availability Deployment

```
┌─────────────────────────────────────────────────────────────┐
│                        Load Balancer                         │
│                   (TLS Termination)                          │
└──────┬───────────────────────────────────────┬──────────────┘
       │                                       │
       ▼                                       ▼
┌──────────────────┐                    ┌──────────────────┐
│  moonbunny #1    │                    │  moonbunny #2    │
│  - gRPC: 50051   │                    │  - gRPC: 50051   │
│  - MCP: 8080     │◄───►──────────────►│  - MCP: 8080     │
│  - Health: 8081  │   Shared State     │  - Health: 8081  │
└──────────────────┘   (Redis/Consul)    └──────────────────┘
       │                                       │
       └─────────────────┬─────────────────────┘
                         ▼
              ┌─────────────────────┐
              │   Script Store      │
              │   (Shared Volume)   │
              └─────────────────────┘
```

### 8.4 Monitoring Stack

```
┌───────────────────────────────────────────────────────────────┐
│                         moonbunny                             │
│  ┌──────────┐  ┌──────────┐  ┌──────────┐                    │
│  │ Metrics  │  │ Logs     │  │ Traces   │                    │
│  │ Exporter │  │ Exporter │  │ Exporter │                    │
│  └────┬─────┘  └────┬─────┘  └────┬─────┘                    │
└───────┼────────────┼────────────┼─────────────────────────────┘
        │            │            │
        ▼            ▼            ▼
┌──────────────┐  ┌──────────┐  ┌──────────┐
│ Prometheus   │  │ Loki     │  │ Jaeger   │
│ (Metrics)    │  │ (Logs)   │  │ (Traces) │
└──────┬───────┘  └────┬─────┘  └────┬─────┘
       │               │               │
       └───────────────┴───────────────┘
                       ▼
              ┌────────────────┐
              │ Grafana        │
              │ (Dashboard)    │
              └────────────────┘
```

---

## Appendix A: Performance Considerations

### A.1 Lua VM Pool Tuning
- **Pool Size**: 2-50 VMs (configurable)
- **VM Lifecycle**: Reuse VMs, reset state between uses
- **Memory**: ~2-4MB per VM baseline

### A.2 Script Caching
- Cache compiled bytecode in memory
- LRU eviction policy for large script sets
- Hash-based cache invalidation

### A.3 Network Optimization
- gRPC connection pooling
- HTTP/2 multiplexing
- Compression for large payloads

### A.4 Metrics to Track
- VM pool hit/miss ratio
- Script execution latency (p50, p95, p99)
- Active connections
- Memory usage per VM
- Policy violations count

---

## Appendix B: Error Handling Strategy

### B.1 Error Categories
1. **Client Errors (4xx)**:
   - Invalid input
   - Authentication/authorization failures
   - Resource not found

2. **Server Errors (5xx)**:
   - VM acquisition failures
   - Script execution errors
   - Internal errors

3. **Execution Errors**:
   - Lua runtime errors
   - Timeout violations
   - Resource limit violations

### B.2 Error Response Format
```go
type ErrorResponse struct {
    Code      string                 `json:"code"`
    Message   string                 `json:"message"`
    Details   map[string]interface{} `json:"details,omitempty"`
    RequestID string                 `json:"request_id"`
}
```

### B.3 Recovery Strategies
- **VM Crash**: Release VM, acquire new one, retry
- **Script Error**: Return error with details, log stack trace
- **Resource Exhaustion**: Queue request, reject if queue full
- **Network Failure**: Retry with exponential backoff

---

## Appendix C: Observability

### C.1 Logging
- **Format**: Structured JSON logs
- **Levels**: DEBUG, INFO, WARN, ERROR
- **Fields**: timestamp, request_id, level, message, context

### C.2 Metrics (Prometheus)
- **Counters**: `script_executions_total`, `errors_total`
- **Gauges**: `vm_pool_size`, `active_executions`
- **Histograms**: `execution_duration_seconds`, `vm_acquire_duration`

### C.3 Tracing (OpenTelemetry)
- Trace: gRPC request → execution → VM operations
- Spans: Script loading, VM acquire, execution, cleanup
- Context propagation across all components

---

## Appendix D: Configuration Management

### D.1 Configuration Hierarchy
1. Default values (embedded in binary)
2. Config file (YAML)
3. Environment variables
4. Command-line flags (highest priority)

### D.2 Hot Reload
- Support SIGHUP for config reload
- Validate config before applying
- Graceful transition on changes

---

*Document Version: 1.0*
*Last Updated: 2025-01-25*
*Author: Moonbunny Architecture Team*
