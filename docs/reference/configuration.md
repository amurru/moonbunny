# Configuration Reference

Moonbunny configuration is stored as JSON and can be embedded directly into the
binary using the MBXC format.

## Configuration File

Default path: `moonbunny.json` (override with `MOONBUNNY_CONFIG` env var).

## Full Schema

```json
{
    "grpc": {
        "port": 50051,
        "host": "0.0.0.0",
        "timeout_seconds": 30
    },
    "mcp": {
        "port": 50052,
        "host": "0.0.0.0",
        "path": "/mcp",
        "mtls": {
            "enabled": false,
            "cert_file": "certs/server.crt",
            "key_file": "certs/server.key",
            "ca_cert_file": "certs/ca.crt"
        }
    },
    "lua": {
        "max_memory_mb": 512,
        "timeout_seconds": 300
    },
    "auth": {
        "mtls": {
            "enabled": false,
            "cert_file": "certs/server.crt",
            "key_file": "certs/server.key",
            "ca_cert_file": "certs/ca.crt"
        }
    },
    "logging": {
        "remote_enabled": false,
        "remote_endpoint": "udp://admin.example.com:5140",
        "level": "info"
    }
}
```

## Fields

### `grpc`

gRPC server configuration.

| Field | Type | Default | Description |
|---|---|---|---|
| `port` | int | `50051` | gRPC server listen port |
| `host` | string | `"0.0.0.0"` | gRPC server bind address |
| `timeout_seconds` | int | `30` | Request timeout in seconds |

### `mcp`

MCP Streamable HTTP server configuration. The `mtls` block is independent of
`auth.mtls` (which governs gRPC), so each transport can be secured separately.

| Field | Type | Default | Description |
|---|---|---|---|
| `port` | int | `50052` | MCP server listen port |
| `host` | string | `"0.0.0.0"` | MCP server bind address |
| `path` | string | `"/mcp"` | Streamable HTTP endpoint path (replaces the deprecated `sse_path`) |
| `mtls.enabled` | bool | `false` | Enable mutual TLS for the MCP server |
| `mtls.cert_file` | string | `"certs/server.crt"` | MCP server certificate path |
| `mtls.key_file` | string | `"certs/server.key"` | MCP server key path |
| `mtls.ca_cert_file` | string | `"certs/ca.crt"` | CA certificate for verifying MCP client certs |

### `lua`

Lua engine resource limits.

| Field | Type | Default | Description |
|---|---|---|---|
| `max_memory_mb` | int | `512` | Maximum Lua VM memory in MB |
| `timeout_seconds` | int | `300` | Maximum script execution time |

### `auth`

Authentication configuration.

| Field | Type | Default | Description |
|---|---|---|---|
| `mtls.enabled` | bool | `false` | Enable mTLS authentication |
| `mtls.cert_file` | string | `"certs/server.crt"` | Server certificate path |
| `mtls.key_file` | string | `"certs/server.key"` | Server key path |
| `mtls.ca_cert_file` | string | `"certs/ca.crt"` | CA certificate path |

### `logging`

Remote logging configuration.

| Field | Type | Default | Description |
|---|---|---|---|
| `remote_enabled` | bool | `false` | Enable remote UDP logging |
| `remote_endpoint` | string | `"udp://admin.example.com:5140"` | UDP endpoint address |
| `level` | string | `"info"` | Log level |

Log levels: `debug`, `info`, `warn`, `error`.

## MBXC Binary Format

The configuration is appended to the binary at build time using the MBXC
(MoonBunny Config) format:

```
┌──────────────┬──────────┬──────────┬──────────┬──────────┐
│ MBXC_START   │ version  │ length   │ payload  │ CRC32    │
│ (10 bytes)   │ (2B)     │ (4B)     │ (JSON)   │ (4B)     │
└──────────────┴──────────┴──────────┴──────────┴──────────┘
┌──────────┐
│ MBXC_END │
│ (8 bytes)│
└──────────┘
```

- **MBXC_START** -- start marker (10 bytes): `MBCFG0001`
- **version** -- format version (2 bytes, big-endian): `0x0001`
- **length** -- JSON payload length (4 bytes, big-endian)
- **payload** -- JSON configuration (variable length)
- **CRC32** -- IEEE CRC32 checksum over the payload (4 bytes)
- **MBXC_END** -- end marker (8 bytes): `MBCFG_END`

### Startup Validation

On startup, the binary:

1. Reads the last N bytes of itself (the config section)
2. Validates the start and end markers
3. Decompresses the JSON payload
4. Verifies the CRC32 checksum
5. Applies the configuration

**Exit codes:**

| Code | Meaning |
|---|---|
| `1` | No embedded config found |
| `2` | Config data invalid |
| `3` | CRC32 checksum mismatch |

### Validation Rules

The `xiaotu validate` command checks:

- `grpc.port` -- must be between 1 and 65535
- `mcp.port` -- must be between 1 and 65535
- `lua.max_memory_mb` -- must be positive
- `lua.timeout_seconds` -- must be positive
- `grpc.timeout_seconds` -- must be positive
- `logging.level` -- must be one of `debug`, `info`, `warn`, `error`
- If `auth.mtls.enabled` is true, the gRPC cert files must exist and be readable
- If `mcp.mtls.enabled` is true, the MCP cert/key/CA files must exist and be readable

## Using xiaotu

```bash
# Set values (dotted key syntax)
./bin/xiaotu set grpc.port 50051
./bin/xiaotu set mcp.port 50052
./bin/xiaotu set logging.remote_endpoint "udp://admin.example.com:5140"

# Read values
./bin/xiaotu get grpc.port

# Show all config
./bin/xiaotu show

# Validate
./bin/xiaotu validate

# Pack into binary
./bin/xiaotu pack ./bin/moonbunny

# Unpack from binary
./bin/xiaotu unpack ./bin/moonbunny
```

For detailed xiaotu documentation, see the [xiaotu CLI reference](xiaotu.md).
