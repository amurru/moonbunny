# xiaotu CLI Reference

xiaotu is the companion CLI for managing moonbunny's embedded configuration.

## Commands

### `configure`

Interactive configuration wizard (stub -- not fully implemented).

```bash
./bin/xiaotu configure
```

### `set`

Set a configuration value using dotted-key syntax.

```bash
./bin/xiaotu set <key> <value>
```

Examples:

```bash
./bin/xiaotu set grpc.port 50051
./bin/xiaotu set mcp.port 50052
./bin/xiaotu set lua.max_memory_mb 1024
./bin/xiaotu set lua.timeout_seconds 300
./bin/xiaotu set auth.mtls.enabled true
./bin/xiaotu set auth.mtls.cert_file certs/server.crt
./bin/xiaotu set auth.mtls.key_file certs/server.key
./bin/xiaotu set auth.mtls.ca_cert_file certs/ca.crt
./bin/xiaotu set logging.remote_enabled true
./bin/xiaotu set logging.remote_endpoint "udp://admin.example.com:5140"
./bin/xiaotu set logging.level "info"
```

### `get`

Read a configuration value.

```bash
./bin/xiaotu get <key>
```

Examples:

```bash
./bin/xiaotu get grpc.port
./bin/xiaotu get lua.max_memory_mb
./bin/xiaotu get logging.remote_endpoint
```

### `show`

Display the entire configuration.

```bash
./bin/xiaotu show
```

Output is the full configuration as formatted JSON.

### `validate`

Validate the configuration against schema rules.

```bash
./bin/xiaotu validate
```

### `pack`

Embed the configuration into a moonbunny binary.

```bash
./bin/xiaotu pack <binary-path>
```

The configuration is appended to the binary in MBXC format. The server reads
it from itself at startup.

```bash
./bin/xiaotu pack ./bin/moonbunny
```

### `unpack`

Extract the embedded configuration from a moonbunny binary.

```bash
./bin/xiaotu unpack <binary-path>
```

Example:

```bash
./bin/xiaotu unpack ./bin/moonbunny
# Outputs: Packed config: {"grpc":{"port":50051,"host":"0.0.0.0",...}}
```

### `--help`

Display usage information.

```bash
./bin/xiaotu --help
```

## Build

```bash
make build-xiaotu     # Go build
go build -o bin/xiaotu ./cmd/xiaotu
```

## Usage Flow

```bash
# 1. Build xiaotu
make build-xiaotu

# 2. Create/update configuration
./bin/xiaotu set grpc.port 50051
./bin/xiaotu set mcp.port 50052

# 3. Review
./bin/xiaotu show

# 4. Validate
./bin/xiaotu validate

# 5. Pack into the moonbunny binary
./bin/xiaotu pack ./bin/moonbunny

# 6. Deploy the single binary (config travels with it)
scp ./bin/moonbunny user@remote-server:/usr/local/bin/

# 7. Verify on remote
ssh user@remote-server "./bin/xiaotu unpack /usr/local/bin/moonbunny"
```

## Exit Codes

| Code | Meaning |
|---|---|
| `0` | Success |
| `1` | General error (missing args, file not found) |
| `2` | Configuration validation failed |
| `3` | Pack/unpack failed |

## Related

- [Configuration Reference](configuration.md) -- full config schema
- [Getting Started](../getting-started.md) -- build and run
- [Remote Deployment](../development.md#remote-deployment-workflow)
