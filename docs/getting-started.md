# Getting Started

## Prerequisites

- Go 1.25.4+
- `protoc` + `protoc-gen-go` + `protoc-gen-go-grpc` (only needed to regenerate
  proto code; generated files are committed)
- Docker (for end-to-end tests)

## Build

```bash
go mod download
make build          # build moonbunny binary
make build-xiaotu   # build xiaotu config tool
```

## Configure

Configuration lives in `moonbunny.json` (override the path with the
`MOONBUNNY_CONFIG` environment variable). `xiaotu` edits it:

```bash
./bin/xiaotu set grpc.port 50051
./bin/xiaotu set mcp.port 50052
./bin/xiaotu set logging.remote_enabled true
./bin/xiaotu set logging.remote_endpoint udp://admin.example.com:5140
./bin/xiaotu show
./bin/xiaotu validate
```

## Run

Pack the config into the binary (the server reads it from itself at startup):

```bash
./bin/xiaotu pack ./bin/moonbunny
./bin/moonbunny          # reads embedded config, serves gRPC :50051 + MCP :50052
```

Without a packed config the binary exits with code 1 and prints the fix steps.

## Test It

### Via gRPC

Use the gRPC client example from the [API guide](guides/grpc-api.md), or use
`grpcurl`:

```bash
# List registered tools
grpcurl -plaintext localhost:50051 moonbunny.ToolRegistryService/ListTools

# Execute inline Lua
grpcurl -plaintext -d '{"source": "print(2 + 2)"}' \
  localhost:50051 moonbunny.ExecutionService/Execute
```

### Via MCP

```bash
# List tools
curl -s -X POST http://localhost:50052/ \
  -d '{"method":"tools/list"}'

# Execute Lua
curl -s -X POST http://localhost:50052/ \
  -d '{"method":"tools/call","params":{"source":"print(2+2)"}}'
# -> {"content":[{"type":"text","text":"4\n"}],"isError":false}
```

## Optional: Enable mTLS

```bash
./bin/moonbunny -gen-cert                 # writes certs/{ca,server}.{crt,key}
./bin/xiaotu set auth.mtls.enabled true
./bin/xiaotu set auth.mtls.cert_file certs/server.crt
./bin/xiaotu set auth.mtls.key_file certs/server.key
./bin/xiaotu set auth.mtls.ca_cert_file certs/ca.crt
./bin/xiaotu validate && ./bin/xiaotu pack ./bin/moonbunny
```

The generated server certificate is valid for `localhost` and `127.0.0.1`.
Regenerate with production SANs for real deployments. Clients must present a
certificate signed by the CA.

## Run Tests

```bash
make test           # go test ./...
make test-race      # race detector
make e2e            # end-to-end tests (Docker Compose)
make e2e-host       # E2E tests on host against published ports
```

## What's Next?

- [Architecture Overview](architecture.md) -- understand the system design
- [gRPC API Guide](guides/grpc-api.md) -- write clients against the API
- [MCP Interface](guides/mcp-interface.md) -- connect AI agents
- [Lua Scripts Guide](guides/lua-scripts.md) -- write scripts for the engine
