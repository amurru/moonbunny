# Moonbunny

![Build](https://img.shields.io/github/workflow/status/shodow/moonbunny/CI)
![Go](https://img.shields.io/badge/Go-1.25.4-blue)
![License](https://img.shields.io/badge/License-MIT-green)

Moonbunny is an intelligence security spearhead tool built in Go that combines Lua scripting with high-performance gRPC APIs and AI-powered MCP (Model Context Protocol) integration. It enables dynamic security tooling through on-the-fly script loading and provides a powerful interface for AI agents to control and extend functionality.

## Features

- **🔥 Lua Script Engine**: Embedded gopher-lua VM with sandboxed execution
- **⚡ High-Performance gRPC API**: Binary protocol for script management and execution
- **🤖 AI Agent Control**: MCP interface for AI-powered security operations
- **🔐 Security-First**: mTLS authentication, Lua sandboxing, resource limits
- **🔄 Async Execution**: Long-running scripts with polling and streaming support
- **📊 Real-time Monitoring**: Built-in metrics and structured logging

## Quick Start

### Prerequisites

- Go 1.25.4 or later
- SSL/TLS certificates for mTLS authentication
- A Lua editor for script development (VSCode with Lua extension recommended)

### Installation

```bash
# Clone the repository
git clone https://github.com/shodow/moonbunny.git
cd moonbunny

# Install dependencies
go mod download

# Generate protobuf definitions
make protogen

# Build the application
go build -o bin/moonbunny ./cmd/moonbunny
```

### Configuration

Create a `config.yaml` file (see [Configuration](#configuration) for details):

```yaml
server:
  name: moonbunny
  environment: development

grpc:
  port: 50051
  host: 0.0.0.0
  max_recv_msg_size: 4194304
  max_send_msg_size: 4194304

mcp:
  port: 50052
  host: 0.0.0.0
  sse_path: /sse

lua:
  script_paths:
    - ./scripts
  allowed_modules:
    - base
    - table
    - string
    - math
    - system
    - network
  max_memory_mb: 512
  timeout_seconds: 300
  sandbox_enabled: true

auth:
  mtls:
    enabled: true
    cert_file: ./certs/server.crt
    key_file: ./certs/server.key
    ca_cert_file: ./certs/ca.crt
    client_ca_paths:
      - ./certs/clients

logging:
  level: info
  format: json
  output: stdout
```

### Running

```bash
# With default config
./bin/moonbunny

# With custom config
./bin/moonbunny -config /path/to/config.yaml

# Generate sample certificates
./bin/moonbunny -gen-cert
```

Moonbunny will start two servers:
- **gRPC Server**: `localhost:50051` - For script management and execution
- **MCP Server**: `localhost:50052` - For AI agent communication (SSE)

## Architecture

### Core Components

```
┌─────────────────────────────────────────────────────────────────┐
│                    moonbunny                           │
│  ┌─────────────────────────────────────────────────────┐    │
│  │              Application Layer                  │    │
│  │  ┌──────────┐  ┌──────────┐  ┌──────────┐│    │
│  │  │gRPC Server│  │MCP Server│  │Main      ││    │
│  │  │  :50051   │  │  :50052   │  │Controller ││    │
│  │  └─────┬────┘  └─────┬────┘  └──────┬───┘│    │
│  └────────│────────────────│─────────────│─────────┘    │
│           │                │                │                 │
│  ┌────────▼────────────────▼────────────────▼─────────┐    │
│  │           Core Services Layer                  │    │
│  │  ┌──────────┐  ┌──────────┐  ┌──────────┐│    │
│  │  │Lua Engine │  │Auth      │  │Job       ││    │
│  │  │(gopher-  │  │Manager   │  │Scheduler ││    │
│  │  │ lua)     │  │(mTLS)    │  │          ││    │
│  │  └─────┬────┘  └─────┬────┘  └─────┬────┘│    │
│  └────────│────────────────│─────────────│──────────┘    │
│           │                │                │                │
│  ┌────────▼────────────────▼────────────────▼─────────┐    │
│  │           Data Layer                        │    │
│  │  ┌──────────┐  ┌──────────┐  ┌──────────┐│    │
│  │  │Script    │  │Job       │  │Config    ││    │
│  │  │Registry  │  │Store     │  │Manager   ││    │
│  │  └──────────┘  └──────────┘  └──────────┘│    │
│  └─────────────────────────────────────────────────────┘    │
│                                                       │
└───────────────────────────────────────────────────────────────┘
```

### Services

#### gRPC Services
- **ScriptService**: Load, unload, reload scripts
- **ExecutionService**: Execute Lua code, call functions, streaming support
- **StatusService**: Server health and metrics

#### MCP Services
- **tools/list**: Discover available Lua functions
- **tools/call**: Execute Lua functions from AI agents
- **resources/list**: List available resources
- **prompts/list**: Access pre-built instruction templates

## Usage Examples

### Loading and Executing Scripts via gRPC

```go
package main

import (
    "context"
    "crypto/tls"
    "log"
    
    "google.golang.org/grpc"
    "google.golang.org/grpc/credentials"
    
    "shodow/moonbunny/pkg/grpc/pb"
)

func main() {
    // Create mTLS connection
    creds, err := credentials.NewClientTLSFromFile("ca.crt", "")
    if err != nil {
        log.Fatal(err)
    }
    
    conn, err := grpc.Dial("localhost:50051", grpc.WithTransportCredentials(creds))
    if err != nil {
        log.Fatal(err)
    }
    defer conn.Close()

    client := pb.NewScriptServiceClient(conn)
    execClient := pb.NewExecutionServiceClient(conn)

    // Load a script
    script, err := client.LoadScript(context.Background(), &pb.LoadScriptRequest{
        Path: "./scripts/security.lua",
        Name: "security",
    })
    if err != nil {
        log.Fatal(err)
    }
    log.Printf("Loaded script: %s", script.Name)

    // Execute Lua code directly
    result, err := execClient.Execute(context.Background(), &pb.ExecuteRequest{
        ScriptName: "security",
        Code:       `scan_network("192.168.1.0/24")`,
    })
    if err != nil {
        log.Fatal(err)
    }
    log.Printf("Execution result: %s", result.Result)
}
```

### AI Agent Control via MCP

```javascript
const { Client } = require('@modelcontextprotocol/sdk-client');

async function controlMoonbunny() {
    const client = new Client({
        name: 'security-agent',
        version: '1.0.0',
    });

    await client.connect(new SSETransport('http://localhost:50052/sse'));

    // Discover available tools
    const tools = await client.listTools();
    console.log('Available security tools:', tools);

    // Execute network scan
    const scanResult = await client.callTool({
        name: 'scan_network',
        arguments: {
            target: '192.168.1.0/24',
            type: 'comprehensive'
        }
    });

    // Analyze results
    const analysis = await client.callTool({
        name: 'analyze_scan',
        arguments: {
            results: scanResult.data,
            severity: 'high'
        }
    });

    return analysis;
}

controlMoonbunny().catch(console.error);
```

### Example Lua Script

```lua
-- scripts/security.lua

local system = require('system')
local network = require('network')

function scan_network(target)
    local cmd = string.format('nmap -sS -oN - %s', target)
    local result = system.execute(cmd)
    return {
        target = target,
        raw_output = result,
        parsed = parse_nmap_output(result),
        timestamp = os.time()
    }
end

function analyze_vulnerabilities(scan_results)
    local vulnerabilities = {}
    local results = network.http_post({
        url = 'https://vulndb.com/api/analyze',
        body = scan_results,
        timeout = 30
    })
    
    return analyze_vuln_results(results)
end

function generate_report(target, vulns)
    local report = {
        target = target,
        generated_at = os.time(),
        vulnerability_count = #vulns,
        vulnerabilities = vulns,
        recommendations = generate_recommendations(vulns)
    }
    
    return json.encode(report)
end

-- Export functions to AI agents
_G.scan_network = scan_network
_G.analyze_vulnerabilities = analyze_vulnerabilities
_G.generate_report = generate_report

-- Script metadata
--[[
    @name security
    @version 1.0.0
    @author Security Team
    @description Network security scanning and vulnerability analysis
--]]
```

### Async Execution Example

```go
// Start long-running job
job, err := execClient.Execute(context.Background(), &pb.ExecuteRequest{
    ScriptName: "security",
    Code:       `deep_scan("192.168.1.0/24")`,
})

// Poll for status
jobId := job.JobId
for {
    status, err := execClient.GetJobStatus(context.Background(), &pb.JobStatusRequest{
        JobId: jobId,
    })
    if err != nil {
        break
    }
    
    fmt.Printf("Job progress: %.1f%%\n", status.Progress * 100)
    
    if status.Status == "completed" {
        fmt.Printf("Result: %s\n", status.Result)
        break
    }
    
    time.Sleep(5 * time.Second)
}
```

## Configuration

### Environment Variables

- `MOONBUNNY_CONFIG_PATH`: Path to configuration file
- `MOONBUNNY_CERT_DIR`: Directory containing certificates
- `MOONBUNNY_LOG_LEVEL`: Override log level (debug, info, warn, error)

### Configuration Options

| Section | Option | Type | Default | Description |
|---------|--------|------|---------|-------------|
| `server` | `name` | string | moonbunny | Server name |
| | `environment` | string | development | Environment mode |
| `grpc` | `port` | int | 50051 | gRPC server port |
| | `host` | string | 0.0.0.0 | gRPC server host |
| | `max_recv_msg_size` | int | 4194304 | Maximum receive message size |
| | `max_send_msg_size` | int | 4194304 | Maximum send message size |
| | `timeout_seconds` | int | 30 | Request timeout |
| `mcp` | `port` | int | 50052 | MCP server port |
| | `host` | string | 0.0.0.0 | MCP server host |
| | `sse_path` | string | /sse | SSE endpoint path |
| | `cors_origins` | []string | ["*"] | CORS allowed origins |
| `lua` | `script_paths` | []string | ["./scripts"] | Script search paths |
| | `allowed_modules` | []string | [base, table, string, math, system, network] | Permitted Lua modules |
| | `max_memory_mb` | int | 512 | Maximum memory per script |
| | `timeout_seconds` | int | 300 | Script timeout |
| | `sandbox_enabled` | bool | true | Enable Lua sandbox |
| `auth.mtls` | `enabled` | bool | true | Enable mTLS authentication |
| | `cert_file` | string | ./certs/server.crt | Server certificate |
| | `key_file` | string | ./certs/server.key | Server private key |
| | `ca_cert_file` | string | ./certs/ca.crt | CA certificate |
| | `client_ca_paths` | []string | ["./certs/clients"] | Client CA directories |
| `jobs` | `workers` | int | 4 | Number of worker processes |
| | `queue_size` | int | 100 | Job queue size |
| | `persist_to_disk` | bool | false | Persist jobs to disk |
| | `storage_path` | string | ./data/jobs | Job storage path |
| `logging` | `level` | string | info | Log level |
| | `format` | string | json | Log format (json, text) |
| | `output` | string | stdout | Log output (stdout, stderr, file) |

## Security

### Authentication

Moonbunny uses mutual TLS (mTLS) for authentication:

1. **Server Authentication**: Presents certificate to clients
2. **Client Authentication**: Clients must present valid certificate
3. **Certificate Validation**: Verifies signature, expiration, and CRL
4. **Whitelist**: Only approved clients can connect

### Sandboxing

Lua scripts run in a sandboxed environment with restrictions:

- **Module Whitelisting**: Only specified modules are available
- **Memory Limits**: Configurable memory usage caps
- **Execution Timeout**: Prevents infinite loops
- **Restricted I/O**: Limited file system access
- **Resource Quotas**: CPU, memory, and concurrent execution limits

### Security Best Practices

1. **Certificate Management**: Store certificates securely, rotate regularly
2. **Network Security**: Use firewalls to restrict access to Moonbunny ports
3. **Script Validation**: Review Lua scripts before loading in production
4. **Resource Monitoring**: Set appropriate limits for your environment
5. **Audit Logging**: Enable comprehensive logging for security events

## API Reference

### gRPC API

#### ScriptService

```protobuf
service ScriptService {
  rpc ListScripts(ListScriptsRequest) returns (ListScriptsResponse);
  rpc LoadScript(LoadScriptRequest) returns (ScriptInfo);
  rpc UnloadScript(UnloadScriptRequest) returns (UnloadResponse);
  rpc ReloadScript(ReloadScriptRequest) returns (ScriptInfo);
}
```

#### ExecutionService

```protobuf
service ExecutionService {
  rpc Execute(ExecuteRequest) returns (ExecuteResponse);
  rpc ExecuteFunction(FunctionCallRequest) returns (ExecuteResponse);
  rpc ExecuteStream(ExecuteRequest) returns (stream ExecutionEvent);
  rpc GetJobStatus(JobStatusRequest) returns (JobStatusResponse);
}
```

#### StatusService

```protobuf
service StatusService {
  rpc GetStatus(StatusRequest) returns (StatusResponse);
}
```

### MCP API

#### Tools

- `tools/list`: List available Lua functions
- `tools/call`: Execute a Lua function

#### Resources

- `resources/list`: List available resources
- `resources/read`: Read resource contents
- `resources/templates/list`: Discover resource templates

#### Prompts

- `prompts/list`: List available prompts
- `prompts/get`: Get prompt details

## Development

### Building from Source

```bash
# Clone repository
git clone https://github.com/shodow/moonbunny.git
cd moonbunny

# Install dependencies
go mod download

# Generate protobuf code
make protogen

# Build application
go build -o bin/moonbunny ./cmd/moonbunny

# Run tests
make test

# Run linter
make lint

# Format code
make fmt
```

### Project Structure

```
moonbunny/
├── cmd/moonbunny/              # Application entry point
├── pkg/
│   ├── lua/                    # Lua engine and scripting
│   ├── grpc/                   # gRPC services
│   ├── mcp/                    # MCP protocol implementation
│   ├── auth/                   # Authentication
│   ├── jobs/                   # Job scheduling
│   ├── config/                 # Configuration
│   └── util/                   # Utilities (logging, metrics)
├── proto/                     # Protocol definitions
├── scripts/                   # Lua scripts
├── config/                    # Configuration files
├── certs/                     # Certificates
└── docs/                      # Documentation
```

### Contributing

1. Fork the repository
2. Create a feature branch (`git checkout -b feature/amazing-feature`)
3. Commit your changes (`git commit -m 'Add amazing feature'`)
4. Push to the branch (`git push origin feature/amazing-feature`)
5. Open a Pull Request

### Testing

Moonbunny includes comprehensive testing:

```bash
# Run all tests
make test

# Run unit tests
make test-unit

# Run integration tests
make test-integration

# Run security tests
make test-security

# Run benchmarks
make bench
```

## Monitoring

### Metrics

Moonbunny exposes metrics at the `/metrics` endpoint (when configured with monitoring):

- `moonbunny_executions_total`: Total number of executions
- `moonbunny_execution_duration_seconds`: Execution duration histogram
- `moonbunny_scripts_loaded`: Number of loaded scripts
- `moonbunny_jobs_pending`: Pending job count
- `moonbunny_jobs_active`: Active job count
- `moonbunny_errors_total`: Total error count

### Logging

Structured logging is supported with JSON format:

```json
{
  "level": "info",
  "timestamp": "2024-01-20T10:00:00Z",
  "service": "grpc",
  "method": "ScriptService.LoadScript",
  "duration": 123.456,
  "script": "security.lua",
  "status": "success"
}
```

## Troubleshooting

### Common Issues

#### Connection Refused
```bash
# Check if servers are running
netstat -tulpn | grep 50051  # gRPC
netstat -tulpn | grep 50052  # MCP

# Check firewall rules
sudo ufw status
```

#### Certificate Errors
```bash
# Verify certificates
openssl x509 -in certs/server.crt -text
openssl x509 -in certs/ca.crt -text

# Check certificate expiration
openssl x509 -enddate -noout -in certs/server.crt
```

#### Lua Script Errors
```bash
# Check script syntax
moonbunny -check-script ./scripts/my_script.lua

# Enable debug logging
MOONBUNNY_LOG_LEVEL=debug ./bin/moonbunny
```

#### Resource Exhaustion
```bash
# Monitor memory usage
top -p $(pgrep moonbunny)

# Check job queue
curl -k https://localhost:50051/moonbunny.StatusService/GetStatus
```

### Debug Commands

```bash
# Generate debug information
./bin/moonbunny -debug

# Export configuration
./bin/moonbunny -dump-config

# Health check
curl -k https://localhost:50051/moonbunny.StatusService/GetStatus
```

## License

This project is licensed under the MIT License - see the [LICENSE](LICENSE) file for details.

## Acknowledgments

- [gopher-lua](https://github.com/yuin/gopher-lua) - Pure Go implementation of Lua
- [gRPC](https://grpc.io/) - High-performance RPC framework
- [Model Context Protocol](https://modelcontextprotocol.io/) - AI tool integration protocol

## Support

- **Documentation**: [GitHub Wiki](https://github.com/shodow/moonbunny/wiki)
- **Issues**: [GitHub Issues](https://github.com/shodow/moonbunny/issues)
- **Discussions**: [GitHub Discussions](https://github.com/shodow/moonbunny/discussions)
- **Security**: [Security Policy](https://github.com/shodow/moonbunny/security/policy)

---

**Moonbunny** - Security tooling reimagined for the AI era. 🚀