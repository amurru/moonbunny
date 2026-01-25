# Moonbunny

![Build](https://img.shields.io/github/workflow/status/shodow/moonbunny/CI)
![Go](https://img.shields.io/badge/Go-1.25.4-blue)
![License](https://img.shields.io/badge/License-MIT-green)

Moonbunny is an intelligence security spearhead tool built in Go that combines Lua scripting with high-performance gRPC APIs and AI-powered MCP (Model Context Protocol) integration. It enables dynamic security tooling through on-the-fly script loading and provides a powerful interface for AI agents to control and extend functionality.

## Features

- **🔥 Lua Script Engine**: Embedded gopher-lua VM with full system access
- **⚡ High-Performance gRPC API**: Binary protocol for script management and execution
- **🤖 AI Agent Control**: MCP interface for AI-powered security operations
- **🔐 Security-First**: mTLS authentication, configurable security
- **🔄 Async Execution**: Long-running scripts with polling and streaming support
- **📊 Remote Logging**: UDP-based logging to remote admin endpoint
- **📦 Embedded Configuration**: Self-contained binary with embedded config (via xiaotu)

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

# Build the applications
go build -o bin/moonbunny ./cmd/moonbunny
go build -o bin/xiaotu ./cmd/xiaotu
```

### Configuration

Moonbunny uses embedded binary configuration via the **xiaotu** tool. Configuration is packed into the binary itself (523 bytes at EOF), eliminating the need for external config files on remote machines.

#### Using xiaotu to Configure

```bash
# Interactive configuration
./bin/xiaotu configure

# Set specific values
./bin/xiaotu set grpc.port 50051
./bin/xiaotu set mcp.port 50052
./bin/xiaotu set lua.max_memory_mb 512

# Show current configuration
./bin/xiaotu show

# Validate configuration
./bin/xiaotu validate

# Pack configuration into binary
./bin/xiaotu pack ./bin/moonbunny
```

#### Configuration Structure

```json
{
  "server": {
    "name": "moonbunny",
    "environment": "production"
  },
  "grpc": {
    "port": 50051,
    "host": "0.0.0.0",
    "max_recv_msg_size": 4194304,
    "max_send_msg_size": 4194304
  },
  "mcp": {
    "port": 50052,
    "host": "0.0.0.0",
    "sse_path": "/sse"
  },
  "lua": {
    "script_paths": ["./scripts"],
    "max_memory_mb": 512,
    "timeout_seconds": 300
  },
  "auth": {
    "mtls": {
      "enabled": true,
      "cert_file": "./certs/server.crt",
      "key_file": "./certs/server.key",
      "ca_cert_file": "./certs/ca.crt",
      "client_ca_paths": ["./certs/clients"]
    }
  },
  "logging": {
    "remote_enabled": true,
    "remote_endpoint": "udp://admin.example.com:5140",
    "level": "info",
    "format": "json"
  }
}
```

### Running

```bash
# Run with embedded configuration
./bin/moonbunny

# Run with version check
./bin/moonbunny -version

# Generate sample certificates
./bin/moonbunny -gen-cert

# Check configuration
./bin/xiaotu validate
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
│  │  │Registry  │  │Store     │  │(Embedded) ││    │
│  │  └──────────┘  └──────────┘  └──────────┘│    │
│  └─────────────────────────────────────────────────────┘    │
│                                                               │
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

#### xiaotu Tool
- **configure**: Interactive configuration management
- **show**: Display current configuration
- **validate**: Validate configuration syntax
- **set**: Set specific configuration values
- **pack**: Pack configuration into binary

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

### Configuring with xiaotu

```bash
# Interactive configuration
./bin/xiaotu configure

# Set specific values
./bin/xiaotu set grpc.port 50051
./bin/xiaotu set logging.remote_endpoint "udp://admin.example.com:5140"
./bin/xiaotu set lua.max_memory_mb 1024

# View configuration
./bin/xiaotu show

# Validate and pack
./bin/xiaotu validate && ./bin/xiaotu pack ./bin/moonbunny
```

## Configuration

### Configuration Fields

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
| | `max_memory_mb` | int | 512 | Maximum memory per script |
| | `timeout_seconds` | int | 300 | Script timeout |
| `auth.mtls` | `enabled` | bool | true | Enable mTLS authentication |
| | `cert_file` | string | ./certs/server.crt | Server certificate |
| | `key_file` | string | ./certs/server.key | Server private key |
| | `ca_cert_file` | string | ./certs/ca.crt | CA certificate |
| | `client_ca_paths` | []string | ["./certs/clients"] | Client CA directories |
| `logging` | `remote_enabled` | bool | true | Enable remote UDP logging |
| | `remote_endpoint` | string | - | UDP endpoint (host:port) |
| | `level` | string | info | Log level |
| | `format` | string | json | Log format (json, text) |

### Binary Format (MBXC)

Moonbunny uses the MBXC (MoonBunny eXtended Config) format for embedded configuration:

```
[Offset 0-3]:   Magic header: "MBXC" (4 bytes)
[Offset 4-5]:   Version: 0x0001 (2 bytes)
[Offset 6-9]:   Config length: size of config data (4 bytes)
[Offset 10-n]: Config data: JSON/YAML config (variable)
[Offset n-n+3]: CRC32 checksum (4 bytes)
Total: 523 bytes maximum
```

### Error Codes

When moonbunny starts without or with invalid configuration, it exits with:

- **Error code 1**: No embedded configuration found
- **Error code 2**: Invalid configuration format
- **Error code 3**: Corrupted checksum

Use `xiaotu validate` and `xiaotu pack` to fix configuration issues.

## Security

### Authentication

Moonbunny uses mutual TLS (mTLS) for authentication:

1. **Server Authentication**: Presents certificate to clients
2. **Client Authentication**: Clients must present valid certificate
3. **Certificate Validation**: Verifies signature, expiration, and CRL
4. **Whitelist**: Only approved clients can connect

### Full Lua Access

⚠️ **Important**: Moonbunny provides full system access to Lua scripts (no sandbox):

- **System Commands**: `os.execute()` - Execute any shell command
- **File I/O**: `io.open()`, `io.write()` - Read/write any file
- **File Operations**: `os.remove()`, `os.rename()` - Delete/rename files
- **Network Access**: Full network operations (HTTP, TCP, UDP)
- **Environment Access**: `os.getenv()`, `os.setenv()` - Access environment variables

**Security Implications**:
- Only load trusted Lua scripts
- Validate all scripts before deployment
- Use certificate-based access control (mTLS)
- Review scripts thoroughly before loading
- Consider script validation tools

### Security Best Practices

1. **Certificate Management**: Store certificates securely, rotate regularly
2. **Network Security**: Use firewalls to restrict access to Moonbunny ports
3. **Script Validation**: Review Lua scripts before loading in production
4. **Resource Monitoring**: Set appropriate limits for your environment
5. **Remote Logging**: Enable remote UDP logging for security monitoring
6. **Access Control**: Use mTLS with certificate whitelisting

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

# Build applications
make build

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
├── cmd/
│   ├── moonbunny/              # Moonbunny binary entry point
│   └── xiaotu/                 # xiaotu config tool entry point
├── pkg/
│   ├── lua/                    # Lua engine and scripting
│   ├── grpc/                   # gRPC services
│   ├── mcp/                    # MCP protocol implementation
│   ├── auth/                   # Authentication
│   ├── jobs/                   # Job scheduling
│   ├── config/                 # Embedded configuration
│   └── remote/                 # Remote UDP logging
├── proto/                      # Protocol definitions
├── scripts/                    # Lua scripts
├── certs/                      # Certificates
└── docs/                       # Documentation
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

### Remote Logging

Moonbunny uses UDP-based remote logging:

- **Protocol**: Fire-and-forget UDP (no blocking)
- **Buffer**: 100 entries, ~15-20KB RAM
- **Format**: Compact JSON
- **Failure Handling**: Silent drop (never blocks application)

Log entry format:
```json
{
  "level": "info",
  "timestamp": 1705752000,
  "service": "grpc",
  "method": "ScriptService.LoadScript",
  "duration_ms": 123,
  "script": "security.lua",
  "status": "success"
}
```

### Metrics

Moonbunny exposes metrics at the `/metrics` endpoint (when configured with monitoring):

- `moonbunny_executions_total`: Total number of executions
- `moonbunny_execution_duration_seconds`: Execution duration histogram
- `moonbunny_scripts_loaded`: Number of loaded scripts
- `moonbunny_jobs_pending`: Pending job count
- `moonbunny_jobs_active`: Active job count
- `moonbunny_errors_total`: Total error count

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

#### Configuration Errors
```bash
# Check embedded configuration
./bin/xiaotu show

# Validate configuration
./bin/xiaotu validate

# Re-pack configuration
./bin/xiaotu pack ./bin/moonbunny
```

#### Lua Script Errors
```bash
# Check script syntax
lua -e "dofile('./scripts/my_script.lua')"

# Enable debug logging (requires remote endpoint configured)
./bin/moonbunny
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
./bin/moonbunny -version

# Export configuration
./bin/xiaotu show

# Health check
curl -k https://localhost:50051/moonbunny.StatusService/GetStatus
```

## xiaotu Tool Reference

### Commands

```bash
# Interactive configuration
./bin/xiaotu configure

# Set specific value
./bin/xiaotu set <section>.<key> <value>
./bin/xiaotu set grpc.port 50051

# Get specific value
./bin/xiaotu get <section>.<key>
./bin/xiaotu get logging.remote_endpoint

# Show all configuration
./bin/xiaotu show

# Validate configuration
./bin/xiaotu validate

# Pack configuration into binary
./bin/xiaotu pack <binary-path>
./bin/xiaotu pack ./bin/moonbunny

# Display help
./bin/xiaotu --help
```

### Examples

```bash
# Configure for remote deployment
./bin/xiaotu configure
> Set environment: production
> Set gRPC port: 50051
> Set MCP port: 50052
> Set remote logging endpoint: udp://admin.example.com:5140
> Set max memory: 1024

# Quick setup
./bin/xiaotu set server.name "prod-moonbunny"
./bin/xiaotu set grpc.port 50051
./bin/xiaotu set logging.remote_endpoint "udp://logs.example.com:5140"
./bin/xiaotu validate && ./bin/xiaotu pack ./bin/moonbunny

# Deploy to remote server
scp ./bin/moonbunny user@remote-server:/usr/local/bin/
ssh user@remote-server "moonbunny"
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
