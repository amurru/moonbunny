# MCP Interface

The Model Context Protocol (MCP) interface lets AI agents discover and invoke
Lua scripts as tool calls. It runs as a **Streamable HTTP** server (MCP
protocol revisions `2025-03-26` and later) on the configured port (default
`:50052`), at the endpoint path `/mcp`.

!!! note "Streamable HTTP replaces the old HTTP+SSE transport"
    Earlier moonbunny versions exposed the deprecated `2024-11-05` HTTP+SSE
    transport (`/sse` + `/`). That transport was [deprecated by the MCP
    specification](https://modelcontextprotocol.io/specification/2025-06-18/basic/transports)
    in March 2025. The server now uses the official Go MCP SDK's Streamable
    HTTP transport, which uses a single `/mcp` endpoint.

## Protocol

Moonbunny implements the standard MCP methods:

| Method | Description |
|---|---|
| `initialize` | Handshake -- negotiates protocol version, returns server capabilities |
| `tools/list` | List available tools (the built-in `execute_lua` plus any registered tools) |
| `tools/call` | Call a tool by name, or run inline Lua via `execute_lua` |

Sessions are managed with the `Mcp-Session-Id` header assigned by the server
during `initialize`; include it on every subsequent request. The
`MCP-Protocol-Version` header carries the negotiated version. A client that
disconnects or sends `DELETE /mcp` cancels any in-flight tool call (the Lua VM
is bound to the request context).

### Response Format

Tool results follow the standard MCP envelope:

```json
{
    "content": [
        {
            "type": "text",
            "text": "result output here"
        }
    ],
    "isError": false
}
```

## Talking to the Server

Because Streamable HTTP requires a session for multi-request flows, prefer an
MCP client library. A one-shot `initialize` over curl works standalone:

```bash
curl -s -X POST http://localhost:50052/mcp \
  -H "Content-Type: application/json" \
  -H "Accept: application/json, text/event-stream" \
  -H "MCP-Protocol-Version: 2025-11-25" \
  -d '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"curl","version":"1"}}}'
```

The response carries an `Mcp-Session-Id` header; subsequent `tools/list` and
`tools/call` requests must include it.

### From a Go client (recommended)

```go
client := mcp.NewClient(&mcp.Implementation{Name: "agent", Version: "0.0.1"}, nil)
sess, err := client.Connect(ctx, &mcp.StreamableClientTransport{
    Endpoint: "http://localhost:50052/mcp",
}, nil)
if err != nil { log.Fatal(err) }
defer sess.Close()

// List tools, then call the built-in execute_lua.
res, err := sess.CallTool(ctx, &mcp.CallToolParams{
    Name:      "execute_lua",
    Arguments: map[string]any{"source": `print(os.date())`},
})
fmt.Println(res.Content[0].(*mcp.TextContent).Text)
```

### From a Python agent

```python
from mcp import ClientSession
# Connect with any MCP client that speaks Streamable HTTP, pointing at
# http://localhost:50052/mcp, then:
#   tools = await session.list_tools()
#   result = await session.call_tool("execute_lua", {"source": "print(os.date())"})
```

## Calling Tools

### Inline Execution

The built-in `execute_lua` tool runs Lua source on the embedded VM:

```go
res, _ := sess.CallTool(ctx, &mcp.CallToolParams{
    Name:      "execute_lua",
    Arguments: map[string]any{
        "source":  "local sum = 0; for i=1,100 do sum = sum + i end; print(sum)",
        "timeout": 10, // optional, seconds
    },
})
// res.Content[0].(*mcp.TextContent).Text == "5050\n"
```

### Named Tool

Tools registered via the gRPC `ToolRegistryService` are advertised alongside
`execute_lua` and can be called by name. They are kept in sync live: a tool
registered or unregistered over gRPC appears or disappears from `tools/list`
without restarting the server.

```go
res, _ := sess.CallTool(ctx, &mcp.CallToolParams{
    Name:      "encrypt_file",
    Arguments: map[string]any{"path": "/tmp/secret.txt", "key": "my-key"},
})
```

## Cancellation

Cancellation is standard: close the connection or cancel the request context
(and the SDK cancels the tool handler's context, killing the running script).
The non-standard `tools/cancel` method from older versions has been removed.

## Securing the Endpoint (mTLS)

The MCP server supports optional mutual TLS, independent of gRPC mTLS. Generate
certificates and enable it:

```bash
moonbunny -gen-cert                     # creates certs/{ca.crt,server.crt,server.key}
xiaotu set mcp.mtls.enabled true
xiaotu set mcp.mtls.cert_file certs/server.crt
xiaotu set mcp.mtls.key_file certs/server.key
xiaotu set mcp.mtls.ca_cert_file certs/ca.crt
xiaotu pack ./bin/moonbunny
```

With mTLS on, the endpoint becomes `https://host:50052/mcp` and clients must
present a certificate signed by the CA. The server requires and verifies client
certificates (`ClientAuth: RequireAndVerifyClientCert`, TLS 1.2+).

```bash
curl --cert certs/server.crt --key certs/server.key --cacert certs/ca.crt \
     -X POST https://localhost:50052/mcp ...
```

## Error Responses

Errors are returned in the standard MCP format with `isError: true`:

```json
{
    "content": [{"type": "text", "text": "error message"}],
    "isError": true
}
```

| Condition | Response |
|---|---|
| Missing/empty `source` on `execute_lua` | `isError: true` |
| Unknown tool name | MCP error (call returns an error) |
| Lua execution error | `isError: true` -- error message from the VM |
| Cancellation | request context canceled; VM killed |

## Configuration

```json
{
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
    }
}
```

See the [configuration reference](../reference/configuration.md) for all fields.

## Best Practices

1. **Enable mTLS** for any non-localhost deployment, or bind to `127.0.0.1`.
2. **Review registered tools** -- they are discoverable via `tools/list`.
3. **Set timeouts** -- pass `timeout` per call and set `lua.timeout_seconds` for
   a global cap to prevent runaway scripts.
4. **Validate inputs** -- registered-tool scripts receive raw string arguments.
