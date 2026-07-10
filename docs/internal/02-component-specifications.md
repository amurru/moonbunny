# Component Specifications

## Table of Contents
- [1. Lua Engine Package](#1-lua-engine-package)
- [2. gRPC Package](#2-grpc-package)
- [3. MCP Package](#3-mcp-package)
- [4. Security Package](#4-security-package)
- [5. Internal Interfaces](#5-internal-interfaces)

---

## 1. Lua Engine Package (`pkg/lua`)

### 1.1 Overview
The Lua engine package provides a high-level interface for managing Lua VM instances, loading and executing scripts, and bridging between Go and Lua.

### 1.2 File Structure
```
pkg/lua/
├── engine.go       # Main engine and VM pool management
├── loader.go       # Script loading and caching
├── registry.go     # Function and module registry
├── sandbox.go      # Lua sandboxing and restrictions
├── bridge.go       # Go-Lua type conversion
├── monitor.go      # Resource monitoring
├── context.go      # Execution context management
└── types.go        # Common types and interfaces
```

### 1.3 Core Interfaces

#### 1.3.1 Engine Interface
```go
package lua

import (
    "context"
    "time"

    "github.com/yuin/gopher-lua"
)

// Engine manages Lua VM lifecycle and script execution
type Engine interface {
    // Start initializes the engine and VM pool
    Start(ctx context.Context) error

    // Stop gracefully shuts down the engine
    Stop(ctx context.Context) error

    // Execute runs a Lua script or function
    Execute(ctx context.Context, req *ExecuteRequest) (*ExecuteResult, error)

    // ExecuteStream runs a script with streaming output
    ExecuteStream(ctx context.Context, req *ExecuteRequest, output chan<- StreamOutput) error

    // LoadScript loads a Lua script into memory
    LoadScript(ctx context.Context, name, source string) (*Script, error)

    // UnloadScript removes a script from memory
    UnloadScript(ctx context.Context, name string) error

    // GetScript retrieves a loaded script
    GetScript(name string) (*Script, error)

    // ListScripts returns all loaded scripts
    ListScripts() []*Script

    // GetStats returns engine statistics
    GetStats() EngineStats

    // RegisterModule registers a Go module for Lua
    RegisterModule(name string, module Module) error

    // UnregisterModule removes a Go module
    UnregisterModule(name string) error
}

// ExecuteRequest represents a script execution request
type ExecuteRequest struct {
    ScriptName   string                 // Name of script to execute
    Source       string                 // Direct Lua source code
    FunctionName string                 // Function to call (optional)
    Arguments    []interface{}          // Arguments to pass to function
    Environment  map[string]string      // Environment variables
    Options      *ExecutionOptions      // Execution options
    Context      *ExecutionContext      // Execution context
}

// ExecutionResult represents the result of a script execution
type ExecuteResult struct {
    ExecutionID  string
    Status       ExecutionStatus
    Output       string
    Error        error
    ReturnValue  interface{}
    Duration     time.Duration
    MemoryUsed   int64
    StartTime    time.Time
    EndTime      time.Time
    Metrics      map[string]interface{}
}

// StreamOutput represents streaming output from execution
type StreamOutput struct {
    Type      StreamType
    Data      string
    Timestamp time.Time
    Metadata  map[string]interface{}
}

// StreamType represents the type of stream output
type StreamType int
const (
    StreamOutput StreamType = iota
    StreamProgress
    StreamMetric
    StreamError
    StreamComplete
)

// ExecutionOptions configures script execution behavior
type ExecutionOptions struct {
    Timeout          time.Duration
    MaxMemoryMB      int64
    EnableNetwork    bool
    AllowedModules   []string
    CaptureOutput    bool
    CaptureMetrics   bool
    DryRun           bool
    SandboxPolicy    string
}

// ExecutionContext provides execution context
type ExecutionContext struct {
    RequestID    string
    UserID       string
    TraceID      string
    SourceIP     string
    StartTime    time.Time
}
```

#### 1.3.2 VM Pool Interface
```go
// VMPool manages a pool of reusable Lua VM instances
type VMPool interface {
    // Acquire gets a VM from the pool
    Acquire(ctx context.Context) (*lua.LState, error)

    // Release returns a VM to the pool
    Release(vm *lua.LState) error

    // Resize changes the pool size
    Resize(size int) error

    // GetStats returns pool statistics
    GetStats() PoolStats

    // CleanupIdle removes idle VMs
    CleanupIdle() (int, error)

    // Reset resets a VM to initial state
    Reset(vm *lua.LState) error
}

// PoolStats contains VM pool statistics
type PoolStats struct {
    MinSize        int32
    MaxSize        int32
    CurrentSize    int32
    Available      int32
    InUse          int32
    IdleTimeout    time.Duration
    AcquireTimeout time.Duration
    AvgAcquireTime time.Duration
    AvgHoldTime    time.Duration
    TotalAcquired  int64
    TotalReleased  int64
}
```

#### 1.3.3 Script Loader Interface
```go
// ScriptLoader handles loading and caching Lua scripts
type ScriptLoader interface {
    // Load loads a script from source
    Load(name, source string) (*Script, error)

    // LoadFile loads a script from a file
    LoadFile(path string) (*Script, error)

    // Unload removes a script from cache
    Unload(name string) error

    // Get retrieves a cached script
    Get(name string) (*Script, error)

    // List returns all loaded scripts
    List() []*Script

    // Reload reloads a script from source
    Reload(name string) error

    // Validate validates Lua syntax without loading
    Validate(source string) (*ValidationResult, error)
}

// Script represents a loaded Lua script
type Script struct {
    Name     string
    Source   string
    Bytecode []byte
    Metadata ScriptMetadata
    LoadedAt time.Time
    Hash     string
}

// ScriptMetadata contains script metadata
type ScriptMetadata struct {
    Version     string
    Author      string
    Description string
    Dependencies []string
    Tags        map[string]string
}

// ValidationResult contains script validation results
type ValidationResult struct {
    Valid     bool
    Errors    []SyntaxError
    Warnings  []string
}

// SyntaxError represents a syntax error
type SyntaxError struct {
    Line    int
    Column  int
    Message string
}
```

#### 1.3.4 Function Registry Interface
```go
// FunctionRegistry manages registered Lua functions and modules
type FunctionRegistry interface {
    // RegisterModule registers a Go module for Lua
    RegisterModule(name string, module Module) error

    // RegisterFunction registers a single function in a module
    RegisterFunction(moduleName, funcName string, fn LuaFunction) error

    // GetFunction retrieves a registered function
    GetFunction(moduleName, funcName string) (LuaFunction, error)

    // ListModules returns all registered modules
    ListModules() []ModuleInfo

    // ListFunctions returns all functions in a module
    ListFunctions(moduleName string) []FunctionInfo

    // GetModule retrieves a module
    GetModule(name string) (Module, error)
}

// Module represents a Lua module with multiple functions
type Module map[string]LuaFunction

// LuaFunction represents a Lua-callable Go function
type LuaFunction func(*lua.LState) int

// ModuleInfo contains module metadata
type ModuleInfo struct {
    Name         string
    Description  string
    Source       string // "builtin", "custom", "script"
    RegisteredAt time.Time
    Functions    []string
}

// FunctionInfo contains function metadata
type FunctionInfo struct {
    ModuleName   string
    Name         string
    Description  string
    Signature    string
    IsVariadic   bool
    MinArgs      int
    MaxArgs      int
    ReturnType   string
}
```

#### 1.3.5 Sandbox Interface
```go
// SandboxManager enforces security policies on Lua VMs
type SandboxManager interface {
    // ApplyPolicy applies a security policy to a VM
    ApplyPolicy(vm *lua.LState, policy *SecurityPolicy) error

    // EnforceLimits monitors and enforces resource limits
    EnforceLimits(ctx context.Context, vm *lua.LState, limits *ResourceLimits) error

    // ViolationDetected is called when a policy violation occurs
    ViolationDetected(vm *lua.LState, violation *PolicyViolation)

    // GetMetrics returns sandbox metrics
    GetMetrics() SandboxMetrics
}

// SecurityPolicy defines security rules for Lua execution
type SecurityPolicy struct {
    Name             string
    Description      string
    AllowedModules   []string
    BlockedModules   []string
    AllowedFunctions []string
    BlockedFunctions []string
    MaxExecutionTime time.Duration
    MaxMemoryMB      int64
    MaxFileOps       int32
    NetworkAccess    bool
    DebugAccess      bool
}

// ResourceLimits defines resource constraints
type ResourceLimits struct {
    MaxExecutionTime time.Duration
    MaxMemoryMB      int64
    MaxInstructions  int64
}

// PolicyViolation represents a security policy violation
type PolicyViolation struct {
    Type        ViolationType
    Module      string
    Function    string
    Description string
    Timestamp   time.Time
    ScriptName  string
    Blocked     bool
}

// ViolationType represents the type of violation
type ViolationType int
const (
    ViolationModuleAccess ViolationType = iota
    ViolationFunctionCall
    ViolationExecutionTimeout
    ViolationMemoryLimit
    ViolationFileAccess
    ViolationNetworkAccess
)

// SandboxMetrics contains sandbox statistics
type SandboxMetrics struct {
    TotalViolations   int64
    BlockedViolations int64
    ViolationsByType  map[ViolationType]int64
    ViolationsByScript map[string]int64
}
```

### 1.4 Implementation Notes

#### 1.4.1 VM Pool Strategy
- Use buffered channel for VM pool
- Implement lazy initialization (create VMs on first use)
- Use sync.Pool for temporary objects
- Implement VM reset to clear state between uses

#### 1.4.2 Script Caching
- Cache compiled bytecode (lua.Preload)
- Use LRU cache for large script sets
- Hash-based cache invalidation
- Support hot-reload with version tracking

#### 1.4.3 Go-Lua Bridge
- Automatic type conversion for basic types
- Table-to-struct mapping for complex types
- Error handling with Lua error propagation
- Support for channels for async operations

---

## 2. gRPC Package (`pkg/grpc`)

### 2.1 Overview
The gRPC package implements the Protocol Buffer-defined services and handles request routing, authentication, and response formatting.

### 2.2 File Structure
```
pkg/grpc/
├── server.go        # gRPC server initialization
├── handlers.go      # Service implementations
├── interceptor.go  # Authentication and logging interceptors
├── validator.go     # Request validation
├── stream.go        # Streaming response handling
└── middleware.go    # Custom middleware
```

### 2.3 Core Interfaces

#### 2.3.1 Server Interface
```go
package grpc

import (
    "context"
    "net"

    "google.golang.org/grpc"
)

// Server manages the gRPC server lifecycle
type Server interface {
    // Start starts the gRPC server
    Start(ctx context.Context, addr string) error

    // Stop gracefully stops the server
    Stop(ctx context.Context) error

    // GetListener returns the server listener
    GetListener() net.Listener

    // GetServer returns the gRPC server instance
    GetServer() *grpc.Server
}
```

#### 2.3.2 Service Handlers
```go
// ScriptServiceHandler implements the ScriptService gRPC service
type ScriptServiceHandler interface {
    ListScripts(ctx context.Context, req *pb.ListScriptsRequest) (*pb.ListScriptsResponse, error)
    LoadScript(ctx context.Context, req *pb.LoadScriptRequest) (*pb.LoadScriptResponse, error)
    UnloadScript(ctx context.Context, req *pb.UnloadScriptRequest) (*pb.UnloadScriptResponse, error)
    ReloadScript(ctx context.Context, req *pb.ReloadScriptRequest) (*pb.ReloadScriptResponse, error)
    GetScriptInfo(ctx context.Context, req *pb.GetScriptInfoRequest) (*pb.GetScriptInfoResponse, error)
    ValidateScript(ctx context.Context, req *pb.ValidateScriptRequest) (*pb.ValidateScriptResponse, error)
}

// ExecutionServiceHandler implements the ExecutionService gRPC service
type ExecutionServiceHandler interface {
    Execute(ctx context.Context, req *pb.ExecuteRequest) (*pb.ExecuteResponse, error)
    ExecuteStream(req *pb.ExecuteRequest, stream pb.ExecutionService_ExecuteStreamServer) error
    ExecuteBatch(ctx context.Context, req *pb.ExecuteBatchRequest) (*pb.ExecuteBatchResponse, error)
    CancelExecution(ctx context.Context, req *pb.CancelExecutionRequest) (*pb.CancelExecutionResponse, error)
    GetExecutionStatus(ctx context.Context, req *pb.GetExecutionStatusRequest) (*pb.GetExecutionStatusResponse, error)
    ListExecutions(ctx context.Context, req *pb.ListExecutionsRequest) (*pb.ListExecutionsResponse, error)
}

// StatusServiceHandler implements the StatusService gRPC service
type StatusServiceHandler interface {
    GetHealth(ctx context.Context, req *pb.HealthRequest) (*pb.HealthResponse, error)
    GetStats(ctx context.Context, req *pb.StatsRequest) (*pb.StatsResponse, error)
    GetVMStats(ctx context.Context, req *pb.VMStatsRequest) (*pb.VMStatsResponse, error)
    GetExecutionStats(ctx context.Context, req *pb.ExecutionStatsRequest) (*pb.ExecutionStatsResponse, error)
}

// ToolRegistryServiceHandler implements the ToolRegistryService gRPC service
type ToolRegistryServiceHandler interface {
    ListTools(ctx context.Context, req *pb.ListToolsRequest) (*pb.ListToolsResponse, error)
    GetToolDetails(ctx context.Context, req *pb.GetToolDetailsRequest) (*pb.GetToolDetailsResponse, error)
    RegisterTool(ctx context.Context, req *pb.RegisterToolRequest) (*pb.RegisterToolResponse, error)
    UnregisterTool(ctx context.Context, req *pb.UnregisterToolRequest) (*pb.UnregisterToolResponse, error)
    CallTool(ctx context.Context, req *pb.CallToolRequest) (*pb.CallToolResponse, error)
}
```

#### 2.3.3 Interceptor Interface
```go
// Interceptor provides authentication and logging
type Interceptor interface {
    // Unary intercepts unary RPC calls
    Unary(ctx context.Context, req interface{}, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (interface{}, error)

    // Stream intercepts streaming RPC calls
    Stream(srv interface{}, ss grpc.ServerStream, info *grpc.StreamServerInfo, handler grpc.StreamHandler) error
}
```

### 2.4 Authentication Implementation

#### 2.4.1 AuthProvider Interface
```go
// AuthProvider handles authentication and authorization
type AuthProvider interface {
    // Authenticate validates credentials and returns user info
    Authenticate(ctx context.Context, token string) (*UserInfo, error)

    // Authorize checks if user has permission for operation
    Authorize(ctx context.Context, user *UserInfo, resource, operation string) error

    // GetMiddleware returns the authentication middleware
    GetMiddleware() grpc.UnaryServerInterceptor
}

// UserInfo represents authenticated user information
type UserInfo struct {
    ID       string
    Username string
    Roles    []string
    Metadata map[string]string
}
```

### 2.5 Implementation Notes

#### 2.5.1 Request Validation
- Validate all input parameters
- Check resource quotas before execution
- Validate script syntax before loading

#### 2.5.2 Error Handling
- Use gRPC status codes (NotFound, InvalidArgument, etc.)
- Include request IDs in all responses
- Log errors with full context

#### 2.5.3 Streaming
- Use goroutines for background execution
- Implement proper channel closing
- Handle client disconnection gracefully

---

## 3. MCP Package (`pkg/mcp`)

### 3.1 Overview
The MCP package implements the Model Context Protocol server using Server-Sent Events (SSE) and bridges Lua functions to MCP tools.

### 3.2 File Structure
```
pkg/mcp/
├── sse.go          # SSE server and connection management
├── server.go       # MCP server implementation
├── tools.go        # Tool registry and discovery
├── bridge.go       # Lua-MCP bridge
├── protocol.go     # JSON-RPC protocol implementation
├── client.go       # Client connection management
└── types.go        # MCP types and interfaces
```

### 3.3 Core Interfaces

#### 3.3.1 MCP Server Interface
```go
package mcp

import (
    "context"
    "net/http"
)

// MCPServer manages MCP protocol over SSE
type MCPServer interface {
    // Start starts the MCP server
    Start(ctx context.Context, addr string) error

    // Stop stops the MCP server
    Stop(ctx context.Context) error

    // HandleRequest handles an MCP JSON-RPC request
    HandleRequest(ctx context.Context, req *JSONRPCRequest) (*JSONRPCResponse, error)

    // Broadcast sends an event to all connected clients
    Broadcast(event *SSEEvent) error

    // SendToClient sends an event to a specific client
    SendToClient(clientID string, event *SSEEvent) error

    // GetClientCount returns the number of connected clients
    GetClientCount() int
}
```

#### 3.3.2 SSE Gateway Interface
```go
// SSEGateway handles SSE connections
type SSEGateway interface {
    // ServeHTTP handles HTTP requests
    ServeHTTP(w http.ResponseWriter, r *http.Request)

    // Connect registers a new client connection
    Connect(clientID string, w http.ResponseWriter, r *http.Request) (*SSEClient, error)

    // Disconnect removes a client connection
    Disconnect(clientID string) error

    // Send sends an event to a client
    Send(clientID string, event *SSEEvent) error

    // Broadcast sends an event to all clients
    Broadcast(event *SSEEvent) error
}

// SSEClient represents an SSE client connection
type SSEClient struct {
    ID         string
    Writer     http.Flusher
    Connected  bool
    LastSeen   time.Time
    UserAgent  string
    RemoteAddr string
}

// SSEEvent represents an SSE event
type SSEEvent struct {
    ID    string
    Event string // message, tool_call, tool_response, error
    Data  []byte
    Retry int
}
```

#### 3.3.3 Tool Registry Interface
```go
// ToolRegistry manages MCP tools
type ToolRegistry interface {
    // RegisterTool registers a new tool
    RegisterTool(tool *MCPTool) error

    // UnregisterTool removes a tool
    UnregisterTool(name string) error

    // GetTool retrieves a tool
    GetTool(name string) (*MCPTool, error)

    // ListTools returns all registered tools
    ListTools() []*MCPTool

    // ExecuteTool executes a tool with given arguments
    ExecuteTool(ctx context.Context, name string, args map[string]interface{}) (*ToolResult, error)

    // DiscoverFromLua scans Lua modules for tools
    DiscoverFromLua(scriptName string) ([]*MCPTool, error)
}

// MCPTool represents an MCP tool
type MCPTool struct {
    Name        string
    Description string
    InputSchema json.RawMessage // JSON Schema
    OutputSchema json.RawMessage
    Function    LuaFunctionReference
    Category    string
    Enabled     bool
    Metadata    map[string]string
}

// LuaFunctionReference references a Lua function
type LuaFunctionReference struct {
    ScriptName   string
    FunctionName string
}

// ToolResult represents tool execution result
type ToolResult struct {
    Success   bool
    Output    interface{}
    Error     string
    Duration  time.Duration
    RequestID string
}
```

#### 3.3.4 JSON-RPC Protocol Interface
```go
// JSONRPCRequest represents a JSON-RPC 2.0 request
type JSONRPCRequest struct {
    JSONRPC string          `json:"jsonrpc"`
    Method  string          `json:"method"`
    Params  json.RawMessage `json:"params,omitempty"`
    ID      interface{}     `json:"id,omitempty"`
}

// JSONRPCResponse represents a JSON-RPC 2.0 response
type JSONRPCResponse struct {
    JSONRPC string          `json:"jsonrpc"`
    Result  json.RawMessage `json:"result,omitempty"`
    Error   *JSONRPCError   `json:"error,omitempty"`
    ID      interface{}     `json:"id,omitempty"`
}

// JSONRPCError represents a JSON-RPC 2.0 error
type JSONRPCError struct {
    Code    int             `json:"code"`
    Message string          `json:"message"`
    Data    json.RawMessage `json:"data,omitempty"`
}

// JSONRPCHandler handles JSON-RPC methods
type JSONRPCHandler interface {
    // HandleMethod handles a JSON-RPC method call
    HandleMethod(ctx context.Context, method string, params json.RawMessage) (interface{}, error)

    // HandleNotification handles a JSON-RPC notification (no response)
    HandleNotification(ctx context.Context, method string, params json.RawMessage) error
}
```

### 3.4 Protocol Implementation

#### 3.4.1 Standard MCP Methods
```go
const (
    MethodToolsList    = "tools/list"
    MethodToolsCall    = "tools/call"
    MethodToolsCancel  = "tools/cancel"
    MethodResourcesList = "resources/list"
    MethodResourcesRead = "resources/read"
    MethodPromptsList   = "prompts/list"
    MethodPromptsGet    = "prompts/get"
)
```

#### 3.4.2 Tool Discovery
```go
// DiscoverTools discovers tools from Lua scripts
func DiscoverTools(scriptName string) ([]*MCPTool, error) {
    // 1. Load script
    // 2. Scan for exported functions with @tool annotations
    // 3. Generate JSON schemas from function signatures
    // 4. Register tools
}
```

### 3.5 Implementation Notes

#### 3.5.1 SSE Connection Management
- Use goroutines per client
- Implement heartbeats for connection health
- Handle reconnection logic with client IDs
- Use context for graceful shutdown

#### 3.5.2 JSON-RPC Handling
- Validate method names and parameters
- Use reflection or code generation for method routing
- Implement proper error responses with codes
- Support both requests and notifications

#### 3.5.3 Lua-MCP Bridge
- Convert JSON arguments to Lua types
- Call Lua functions via the engine
- Convert Lua return values to JSON
- Handle Lua errors and translate to MCP errors

---

## 4. Security Package (`pkg/security`)

### 4.1 Overview
The security package implements authentication, authorization, and policy enforcement for the system.

### 4.2 File Structure
```
pkg/security/
├── auth.go         # Authentication providers
├── authorizer.go   # Authorization logic (RBAC)
├── policy.go       # Security policy management
├── sandbox.go      # Lua sandbox implementation
├── token.go        # JWT token handling
├── mtls.go         # mTLS certificate validation
└── types.go        # Security types and interfaces
```

### 4.3 Core Interfaces

#### 4.3.1 Authenticator Interface
```go
package security

import (
    "context"
)

// Authenticator provides authentication services
type Authenticator interface {
    // Authenticate validates credentials
    Authenticate(ctx context.Context, credentials Credentials) (*UserInfo, error)

    // ValidateToken validates a token and returns user info
    ValidateToken(ctx context.Context, token string) (*UserInfo, error)

    // GenerateToken generates a token for a user
    GenerateToken(ctx context.Context, user *UserInfo) (string, error)

    // RefreshToken refreshes an existing token
    RefreshToken(ctx context.Context, token string) (string, error)

    // RevokeToken revokes a token
    RevokeToken(ctx context.Context, token string) error
}

// Credentials represents authentication credentials
type Credentials struct {
    Type       AuthType
    Token      string
    Username   string
    Password   string
    APIKey     string
    Certificate *x509.Certificate
}

// AuthType represents the authentication type
type AuthType int
const (
    AuthTypeUnknown AuthType = iota
    AuthTypeJWT
    AuthTypeAPIKey
    AuthTypeBasic
    AuthTypemTLS
)
```

#### 4.3.2 Authorizer Interface
```go
// Authorizer provides authorization services
type Authorizer interface {
    // Authorize checks if user has permission
    Authorize(ctx context.Context, user *UserInfo, resource, action string) error

    // HasRole checks if user has a role
    HasRole(user *UserInfo, role string) bool

    // HasPermission checks if user has a specific permission
    HasPermission(user *UserInfo, permission string) bool

    // GetRoles returns all roles for a user
    GetRoles(user *UserInfo) ([]string, error)

    // GetPermissions returns all permissions for a user
    GetPermissions(user *UserInfo) ([]string, error)
}

// Role represents a user role
type Role struct {
    Name        string
    Description string
    Permissions []string
    InheritFrom []string
}

// Permission represents a permission
type Permission struct {
    Name        string
    Description string
    Resources   []string
    Actions     []string
}
```

#### 4.3.3 Policy Manager Interface
```go
// PolicyManager manages security policies
type PolicyManager interface {
    // LoadPolicy loads a policy from storage
    LoadPolicy(ctx context.Context, name string) (*SecurityPolicy, error)

    // SavePolicy saves a policy to storage
    SavePolicy(ctx context.Context, policy *SecurityPolicy) error

    // DeletePolicy deletes a policy
    DeletePolicy(ctx context.Context, name string) error

    // ListPolicies returns all policies
    ListPolicies(ctx context.Context) ([]*SecurityPolicy, error)

    // EvaluatePolicy evaluates a script against a policy
    EvaluatePolicy(ctx context.Context, script *Script, policy *SecurityPolicy) (*PolicyResult, error)

    // GetActivePolicy returns the active policy for a script
    GetActivePolicy(scriptName string) (*SecurityPolicy, error)

    // SetActivePolicy sets the active policy for a script
    SetActivePolicy(scriptName, policyName string) error
}

// SecurityPolicy defines security rules
type SecurityPolicy struct {
    Name             string
    Description      string
    AllowedModules   []string
    BlockedModules   []string
    AllowedFunctions []string
    BlockedFunctions []string
    MaxExecutionTime time.Duration
    MaxMemoryMB      int64
    MaxFileOps       int32
    NetworkAccess    bool
    DebugAccess      bool
    CreatedAt        time.Time
    UpdatedAt        time.Time
    CreatedBy        string
}

// PolicyResult represents policy evaluation result
type PolicyResult struct {
    Allowed     bool
    Violations  []PolicyViolation
    Warnings    []string
    Reason      string
}
```

#### 4.3.4 JWT Provider Interface
```go
// JWTProvider handles JWT tokens
type JWTProvider interface {
    // Generate generates a JWT token
    Generate(claims *Claims) (string, error)

    // Validate validates a JWT token
    Validate(token string) (*Claims, error)

    // Refresh refreshes a JWT token
    Refresh(token string) (string, error)

    // Revoke revokes a JWT token
    Revoke(token string) error

    // GetSecrets returns the JWT secrets
    GetSecrets() *JWTSecrets
}

// Claims represents JWT claims
type Claims struct {
    UserID    string   `json:"sub"`
    Username  string   `json:"name"`
    Email     string   `json:"email"`
    Roles     []string `json:"roles"`
    IssuedAt  int64    `json:"iat"`
    ExpiresAt int64    `json:"exp"`
    Issuer    string   `json:"iss"`
}

// JWTSecrets contains JWT secrets
type JWTSecrets struct {
    Issuer      string
    SecretKey   string
    ExpiryHours int
}
```

#### 4.3.5 mTLS Provider Interface
```go
// mTLSProvider handles mutual TLS authentication
type mTLSProvider interface {
    // ValidateCertificate validates a client certificate
    ValidateCertificate(cert *x509.Certificate) (*UserInfo, error)

    // LoadCA loads the certificate authority
    LoadCA(caPath string) error

    // GetClientCert returns the client certificate from context
    GetClientCert(ctx context.Context) (*x509.Certificate, error)

    // VerifyPeerCertificate verifies peer certificate chain
    VerifyPeerCertificate(rawCerts [][]byte, verifiedChains [][]*x509.Certificate) error
}
```

### 4.4 Implementation Notes

#### 4.4.1 Role-Based Access Control
- Define default roles: admin, operator, developer, read-only
- Support role inheritance
- Cache role/permission lookups
- Support fine-grained permissions

#### 4.4.2 Policy Enforcement
- Apply policies before script execution
- Monitor for policy violations during execution
- Log all policy violations
- Support policy hot-reloading

#### 4.4.3 Token Management
- Use JWT with RS256 signing (production) or HS256 (dev)
- Implement token blacklist for revocation
- Support token refresh with rotation
- Store tokens securely

---

## 5. Internal Interfaces

### 5.1 Event Bus
```go
package internal

// EventBus handles internal event distribution
type EventBus interface {
    // Subscribe subscribes to events
    Subscribe(topic string, handler EventHandler) error

    // Unsubscribe unsubscribes from events
    Unsubscribe(topic string, handler EventHandler) error

    // Publish publishes an event
    Publish(topic string, event Event) error
}

// EventHandler handles events
type EventHandler func(event Event) error

// Event represents an internal event
type Event struct {
    Type      string
    Data      interface{}
    Timestamp time.Time
    Source    string
}
```

### 5.2 Metrics Exporter
```go
// MetricsExporter exports metrics
type MetricsExporter interface {
    // Counter records a counter metric
    Counter(name string, value float64, labels map[string]string)

    // Gauge records a gauge metric
    Gauge(name string, value float64, labels map[string]string)

    // Histogram records a histogram metric
    Histogram(name string, value float64, labels map[string]string)

    // Export exports metrics to Prometheus
    Export() (io.Reader, error)
}
```

### 5.3 Logger Interface
```go
// Logger provides structured logging
type Logger interface {
    // Debug logs a debug message
    Debug(msg string, fields ...Field)

    // Info logs an info message
    Info(msg string, fields ...Field)

    // Warn logs a warning message
    Warn(msg string, fields ...Field)

    // Error logs an error message
    Error(msg string, fields ...Field)

    // Fatal logs a fatal message and exits
    Fatal(msg string, fields ...Field)

    // With returns a logger with additional fields
    With(fields ...Field) Logger
}

// Field represents a log field
type Field struct {
    Key   string
    Value interface{}
}
```

---

*Document Version: 1.0*
*Last Updated: 2025-01-25*
