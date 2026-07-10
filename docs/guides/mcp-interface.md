# MCP Interface

The Model Context Protocol (MCP) interface allows AI agents to discover and
invoke Lua scripts as tool calls. It runs as an HTTP/SSE server on the
configured port (default `:50052`).

## Protocol

Moonbunny implements a subset of the MCP specification:

| Method | Description |
|---|---|
| `initialize` | Handshake -- returns server capabilities |
| `tools/list` | List available tools |
| `tools/call` | Call a tool by name or inline source |

### Response Format

All responses follow the standard MCP envelope:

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

## Listing Tools

```bash
curl -s -X POST http://localhost:50052/ \
  -H "Content-Type: application/json" \
  -d '{"method": "tools/list"}'
```

Response:

```json
{
    "tools": [
        {
            "name": "execute_lua",
            "description": "Execute Lua code inline",
            "inputSchema": {
                "type": "object",
                "properties": {
                    "source": {
                        "type": "string",
                        "description": "Lua source code to execute"
                    }
                },
                "required": ["source"]
            }
        }
    ],
    "isError": false
}
```

Registered tools (via `ToolRegistryService`) also appear here.

## Calling Tools

### Inline Execution

Pass Lua source directly:

```bash
curl -s -X POST http://localhost:50052/ \
  -H "Content-Type: application/json" \
  -d '{
    "method": "tools/call",
    "params": {
        "source": "local sum = 0; for i=1,100 do sum = sum + i end; print(sum)"
    }
}'
```

Response:

```json
{
    "content": [{"type": "text", "text": "5050\n"}],
    "isError": false
}
```

### Named Tool

Call a tool registered via the gRPC `ToolRegistryService`:

```bash
curl -s -X POST http://localhost:50052/ \
  -H "Content-Type: application/json" \
  -d '{
    "method": "tools/call",
    "params": {
        "name": "encrypt_file",
        "arguments": {
            "path": "/tmp/secret.txt",
            "key": "my-encryption-key"
        }
    }
}'
```

## SSE Stream

An SSE (Server-Sent Events) stream is available for real-time output:

```bash
curl -s -N http://localhost:50052/sse
```

The SSE stream delivers execution output as chunks:

```
event: output
data: {"type":"stdout","data":"step 1\n"}

event: output
data: {"type":"stdout","data":"step 2\n"}

event: result
data: {"type":"result","data":"completed","status":"SUCCESS"}
```

## Error Responses

Errors are returned in the standard MCP format:

```json
{
    "content": [{"type": "text", "text": "error message"}],
    "isError": true
}
```

Common error scenarios:

| Condition | Response |
|---|---|
| No source and no name provided | `isError: true` -- "no source or function name provided" |
| Named tool not found | `isError: true` -- tool not found |
| Lua execution error | `isError: true` -- error message from the VM |
| Invalid JSON request | HTTP 400 |

## From AI Agents

### Claude (via MCP client)

```javascript
{
  "method": "tools/call",
  "params": {
    "source": "system.execute('whoami')"
  }
}
```

### Custom Agent

```python
import requests

def call_moonbunny(source: str) -> str:
    resp = requests.post("http://localhost:50052/", json={
        "method": "tools/call",
        "params": {"source": source}
    })
    result = resp.json()
    if result.get("isError"):
        raise RuntimeError(result["content"][0]["text"])
    return result["content"][0]["text"]

print(call_moonbunny("print(os.date())"))
```

## Configuration

```json
{
    "mcp": {
        "port": 50052,
        "host": "0.0.0.0"
    }
}
```

!!! warning "No TLS on MCP"
    The MCP endpoint does not implement TLS. In production, place it behind a
    reverse proxy (nginx, Caddy, Cloudflare Tunnel) or restrict to localhost.

## Best Practices

1. **Restrict access** -- bind MCP to `127.0.0.1` or use a reverse proxy
2. **Review registered tools** -- they are discoverable via `tools/list`
3. **Set timeouts** -- use `lua.timeout_seconds` to prevent runaway scripts
4. **Use SSE for long-running tasks** to get real-time output
5. **Validate inputs** -- scripts receive raw string arguments
