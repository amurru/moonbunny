# Moonbunny API Guide

This document provides API patterns and guidelines for moonbunny's gRPC and MCP interfaces.

## gRPC API Patterns

### Service Definition

```protobuf
service ScriptService {
  // List all available scripts
  rpc ListScripts(ListScriptsRequest) returns (ListScriptsResponse) {
    option (google.api.http) = {
      get: "/v1/scripts"
    };
  }

  // Load a new script
  rpc LoadScript(LoadScriptRequest) returns (LoadScriptResponse) {
    option (google.api.http) = {
      post: "/v1/scripts"
      body: "*"
    };
  }

  // Unload a script from memory
  rpc UnloadScript(UnloadScriptRequest) returns (UnloadScriptResponse) {
    option (google.api.http) = {
      delete: "/v1/scripts/{name}"
    };
  }

  // Reload a script (hot reload)
  rpc ReloadScript(ReloadScriptRequest) returns (ReloadScriptResponse) {
    option (google.api.http) = {
      post: "/v1/scripts/{name}/reload"
    };
  }
}
```

### Request Validation

```go
func (s *Server) LoadScript(ctx context.Context, req *pb.LoadScriptRequest) (*pb.LoadScriptResponse, error) {
    // Validate request
    if req.Path == "" {
        return nil, status.Error(codes.InvalidArgument, "path is required")
    }

    if req.Name == "" {
        return nil, status.Error(codes.InvalidArgument, "name is required")
    }

    // Validate context (authentication)
    if err := s.authMgr.ValidateContext(ctx); err != nil {
        return nil, status.Errorf(codes.Unauthenticated, "authentication failed: %v", err)
    }

    // Execute logic
    script, err := s.luaEngine.LoadScript(req.Path)
    if err != nil {
        if errors.Is(err, lua.ErrScriptNotFound) {
            return nil, status.Error(codes.NotFound, "script not found")
        }
        return nil, status.Errorf(codes.Internal, "failed to load script: %v", err)
    }

    return &pb.LoadScriptResponse{
        Script:   script,
        Success:   true,
        Message:   "script loaded successfully",
    }, nil
}
```

### Streaming Responses

```go
func (s *Server) ExecuteStream(req *pb.ExecuteRequest, stream pb.ExecutionService_ExecuteStreamServer) error {
    // Validate request
    if err := validateRequest(req); err != nil {
        return err
    }

    // Start execution
    executionId := uuid.New().String()
    resultChan := make(chan *pb.ExecuteStreamResponse)
    errChan := make(chan error)

    go func() {
        // Execute and stream results
        for _, output := range executeLua(req.Code) {
            resp := &pb.ExecuteStreamResponse{
                Type:      pb.ExecuteStreamResponse_STREAM_TYPE_OUTPUT,
                Data:       output,
                Timestamp:  timestamppb.Now(),
                Metadata:   map[string]string{"execution_id": executionId},
            }

            if err := stream.Send(resp); err != nil {
                errChan <- err
                return
            }
        }

        // Send completion event
        complete := &pb.ExecuteStreamResponse{
            Type:      pb.ExecuteStreamResponse_STREAM_TYPE_COMPLETE,
            Timestamp:  timestamppb.Now(),
        }

        if err := stream.Send(complete); err != nil {
            errChan <- err
        }
    }()

    // Wait for completion or error
    select {
    case <-stream.Context().Done():
        return status.Errorf(codes.Canceled, "client disconnected")
    case err := <-errChan:
        return status.Errorf(codes.Internal, "execution failed: %v", err)
    }
}
```

### Error Handling

```go
// Use appropriate gRPC status codes
func handleError(err error) error {
    switch {
    case errors.Is(err, ErrScriptNotFound):
        return status.Error(codes.NotFound, "script not found")
    case errors.Is(err, ErrExecutionTimeout):
        return status.Error(codes.DeadlineExceeded, "execution timeout")
    case errors.Is(err, ErrMemoryLimit):
        return status.Error(codes.ResourceExhausted, "memory limit exceeded")
    case errors.Is(err, ErrPermissionDenied):
        return status.Error(codes.PermissionDenied, "permission denied")
    case errors.Is(err, ErrInvalidArgument):
        return status.Error(codes.InvalidArgument, "invalid argument")
    case errors.Is(err, context.Canceled):
        return status.Error(codes.Canceled, "operation canceled")
    default:
        return status.Error(codes.Internal, "internal error: %v", err)
    }
}
```

### Batch Operations

```go
func (s *Server) ExecuteBatch(ctx context.Context, req *pb.ExecuteBatchRequest) (*pb.ExecuteBatchResponse, error) {
    const maxParallel = 10
    if req.MaxParallel > 0 && req.MaxParallel < maxParallel {
        maxParallel = req.MaxParallel
    }

    // Create semaphore for parallelism
    sem := make(chan struct{}, maxParallel)
    var wg sync.WaitGroup

    responses := make([]*pb.ExecuteResponse, len(req.Requests))
    errors := make(chan error, len(req.Requests))

    // Execute requests in parallel
    for i, r := range req.Requests {
        wg.Add(1)
        go func(idx int, request *pb.ExecuteRequest) {
            defer wg.Done()
            sem <- struct{}{}
            defer func() { <-sem }()

            resp, err := s.Execute(ctx, request)
            responses[idx] = resp
            if err != nil {
                errors <- err
            }
        }(i, r)
    }

    wg.Wait()
    close(errors)

    // Count successes and failures
    var successful, failed int32
    for _, err := range errors {
        if err != nil {
            failed++
        } else {
            successful++
        }
    }

    return &pb.ExecuteBatchResponse{
        Responses:    responses,
        Successful:   successful,
        Failed:       failed,
        TotalTime:    durationpb.New(time.Since(start)),
    }, nil
}
```

## MCP API Patterns

### Tool Definition

```go
type Tool struct {
    Name        string                 `json:"name"`
    Description string                 `json:"description"`
    InputSchema map[string]interface{} `json:"inputSchema"`
    Handler     func(ctx context.Context, params map[string]interface{}) (interface{}, error)
}

// Example tool definition
func (r *ToolsRegistry) RegisterNetworkScanTool() {
    tool := Tool{
        Name:        "network_scan",
        Description: "Scan network for open ports and services",
        InputSchema: map[string]interface{}{
            "type": "object",
            "properties": map[string]interface{}{
                "target": map[string]interface{}{
                    "type":        "string",
                    "description": "Network target (IP address or CIDR range)",
                    "format":      "ipv4",
                },
                "scan_type": map[string]interface{}{
                    "type":        "string",
                    "description": "Type of scan to perform",
                    "enum":        []string{"quick", "full", "custom"},
                    "default":     "quick",
                },
                "ports": map[string]interface{}{
                    "type":        "string",
                    "description": "Comma-separated list of ports (optional)",
                },
            },
            "required": []string{"target"},
        },
        Handler: func(ctx context.Context, params map[string]interface{}) (interface{}, error) {
            return r.executeNetworkScan(ctx, params)
        },
    }

    r.Register("network_scan", tool)
}
```

### Tool Handler Implementation

```go
func (r *ToolsRegistry) executeNetworkScan(ctx context.Context, params map[string]interface{}) (interface{}, error) {
    // Extract and validate parameters
    target, ok := params["target"].(string)
    if !ok {
        return nil, fmt.Errorf("target is required")
    }

    scanType := "quick"
    if t, ok := params["scan_type"].(string); ok {
        scanType = t
    }

    // Execute scan
    result, err := r.luaEngine.Execute(fmt.Sprintf(
        `scan_network("%s", "%s")`,
        target, scanType,
    ))
    if err != nil {
        return nil, fmt.Errorf("scan failed: %w", err)
    }

    return map[string]interface{}{
        "target":     target,
        "scan_type":  scanType,
        "results":    result,
        "completed":  time.Now(),
    }, nil
}
```

### JSON-RPC Request Handling

```go
func (h *ProtocolHandler) HandleRequest(req *JSONRPCRequest) (*JSONRPCResponse, error) {
    // Validate JSON-RPC request
    if req.JSONRPC != "2.0" {
        return nil, fmt.Errorf("unsupported JSON-RPC version")
    }

    if req.ID == nil {
        return nil, fmt.Errorf("request ID is required")
    }

    // Route to handler
    var result interface{}
    var err error

    switch req.Method {
    case "tools/list":
        result, err = h.handleListTools(req.Params)
    case "tools/call":
        result, err = h.handleToolCall(req.Params)
    case "resources/list":
        result, err = h.handleListResources(req.Params)
    case "resources/read":
        result, err = h.handleReadResource(req.Params)
    default:
        return nil, fmt.Errorf("unknown method: %s", req.Method)
    }

    // Build response
    resp := &JSONRPCResponse{
        JSONRPC: "2.0",
        ID:       req.ID,
    }

    if err != nil {
        resp.Error = &RPCError{
            Code:    -32603, // Internal error
            Message: err.Error(),
        }
    } else {
        resp.Result = result
    }

    return resp, nil
}
```

### SSE Event Streaming

```go
func (h *SSEHandler) HandleSSE(w http.ResponseWriter, r *http.Request) {
    // Validate SSE request
    if r.Header.Get("Accept") != "text/event-stream" {
        http.Error(w, "Accept header must be text/event-stream", http.StatusBadRequest)
        return
    }

    // Set SSE headers
    w.Header().Set("Content-Type", "text/event-stream")
    w.Header().Set("Cache-Control", "no-cache")
    w.Header().Set("Connection", "keep-alive")
    w.Header().Set("Access-Control-Allow-Origin", "*")

    // Create event channel
    conn := &Connection{
        ID:        uuid.New().String(),
        EventChan:  make(chan []byte, 100),
        LastSeen:  time.Now(),
    }

    h.Register(conn)
    defer h.Unregister(conn.ID)

    // Send events
    flusher, _ := w.(http.Flusher)

    for {
        select {
        case event := <-conn.EventChan:
            fmt.Fprintf(w, "event: message\n")
            fmt.Fprintf(w, "data: %s\n\n", string(event))
            flusher.Flush()
        case <-r.Context().Done():
            return
        }
    }
}
```

### Resource Templates

```go
func (r *ToolsRegistry) RegisterResourceTemplates() {
    // Dynamic resource template
    r.RegisterResourceTemplate(&ResourceTemplate{
        URI:         "script://{name}/source",
        Name:        "script-source",
        Title:       "Script Source",
        Description: "Get the source code of a loaded script",
        MimeType:    "text/plain",
        Parameters: map[string]interface{}{
            "name": map[string]interface{}{
                "type":        "string",
                "description": "Name of the script",
                "required":    true,
            },
        },
        Handler: func(uri string) (interface{}, error) {
            name := extractParameter(uri, "name")
            return r.luaEngine.GetScriptSource(name)
        },
    })

    // Static resource
    r.RegisterResource(&Resource{
        URI:         "system:info",
        Name:        "system-info",
        Title:       "System Information",
        Description: "General system information",
        MimeType:    "application/json",
        Data: map[string]interface{}{
            "version":    "1.0.0",
            "build_date": time.Now(),
        },
    })
}
```

## Cross-Protocol Patterns

### Lua to MCP Tool Mapping

```go
func (b *LuaMCPBridge) MapLuaFunctionToTool(scriptName, functionName string) *Tool {
    // Get Lua function signature
    signature := b.luaEngine.GetFunctionSignature(scriptName, functionName)

    // Create tool input schema
    inputSchema := map[string]interface{}{
        "type": "object",
        "properties": map[string]interface{}{},
    }

    for _, param := range signature.Parameters {
        inputSchema["properties"].(map[string]interface{})[param.Name] = map[string]interface{}{
            "type":        param.Type,
            "description": param.Description,
        }

        if param.Required {
            if inputSchema["required"] == nil {
                inputSchema["required"] = []string{}
            }
            inputSchema["required"] = append(inputSchema["required"].([]string), param.Name)
        }
    }

    return &Tool{
        Name:        fmt.Sprintf("%s.%s", scriptName, functionName),
        Description: fmt.Sprintf("Call Lua function %s from script %s", functionName, scriptName),
        InputSchema: inputSchema,
        Handler: func(ctx context.Context, params map[string]interface{}) (interface{}, error) {
            return b.callLuaFunction(scriptName, functionName, params)
        },
    }
}
```

### Error Translation

```go
func (b *LuaMCPBridge) translateLuaError(err error) error {
    switch {
    case errors.Is(err, lua.ErrScriptNotFound):
        return fmt.Errorf("tool not found")
    case errors.Is(err, lua.ErrExecutionTimeout):
        return fmt.Errorf("tool execution timeout")
    case errors.Is(err, lua.ErrMemoryLimit):
        return fmt.Errorf("tool resource limit exceeded")
    default:
        return fmt.Errorf("tool execution failed: %w", err)
    }
}
```

## API Versioning

### Semantic Versioning

```go
// API version in response
type APIResponse struct {
    Version string `json:"api_version"`
    Data    interface{} `json:"data"`
}

func wrapResponse(data interface{}) APIResponse {
    return APIResponse{
        Version: "v1",
        Data:    data,
    }
}
```

### Deprecation Warning

```go
type DeprecationWarning struct {
    Feature  string `json:"feature"`
    Reason   string `json:"reason"`
    Replace  string `json:"replacement"`
    Since    string `json:"since"`
    Until    string `json:"until"`
}

func (s *Server) addDeprecationHeader(w http.ResponseWriter) {
    warning := DeprecationWarning{
        Feature: "v1/execute",
        Reason:  "Use v2/execute instead",
        Replace: "v2/execute",
        Since:   "2024-01-01",
        Until:    "2024-12-31",
    }

    w.Header().Set("Deprecation", fmt.Sprintf("%s; see %s", warning.Feature, warning.Replace))
}
```

## API Documentation

### OpenAPI Specification

```yaml
openapi: 3.0.0
info:
  title: Moonbunny API
  version: 1.0.0
  description: Intelligence security spearhead tool API

paths:
  /v1/scripts:
    get:
      summary: List all scripts
      operationId: listScripts
      parameters:
        - name: filter
          in: query
          schema:
            type: string
      responses:
        '200':
          description: Successful response
          content:
            application/json:
              schema:
                $ref: '#/components/scripts/ListScriptsResponse'
    post:
      summary: Load a new script
      operationId: loadScript
      requestBody:
        required: true
        content:
          application/json:
            schema:
              $ref: '#/components/schemas/LoadScriptRequest'
      responses:
        '200':
          description: Script loaded successfully
        '400':
          description: Invalid request
        '401':
          description: Authentication failed

components:
  schemas:
    LoadScriptRequest:
      type: object
      required:
        - name
        - source
      properties:
        name:
          type: string
          description: Name of the script
        source:
          type: string
          description: Lua source code
```

### Example Documentation

```markdown
## Load Script

Loads a Lua script into the moonbunny engine.

### Request

```json
{
  "name": "security_scan",
  "source": "function scan() return true end"
}
```

### Response

```json
{
  "script": {
    "name": "security_scan",
    "version": "1.0.0",
    "loaded": true,
    "loaded_at": "2024-01-20T10:00:00Z"
  },
  "success": true,
  "message": "script loaded successfully"
}
```

### Errors

| Status Code | Description |
|------------|-------------|
| 400 | Invalid request parameters |
| 401 | Authentication failed |
| 404 | Script source not found |
| 500 | Internal server error |
```