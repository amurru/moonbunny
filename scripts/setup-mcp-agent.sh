#!/usr/bin/env bash
# setup-mcp-agent.sh - Configure AI agents (Claude, etc.) to use moonbunny via MCP
# Creates MCP configuration files for AI agent integration

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PROJECT_ROOT="${PROJECT_ROOT:-$SCRIPT_DIR/..}"
CERTS_DIR="${CERTS_DIR:-$PROJECT_ROOT/certs}"
CLIENT_CONFIG_DIR="${CLIENT_CONFIG_DIR:-$PROJECT_ROOT/client-config}"
MCP_CONFIG_DIR="${MCP_CONFIG_DIR:-$PROJECT_ROOT/mcp-config}"
SERVER_HOST="${SERVER_HOST:-localhost}"
MCP_PORT="${MCP_PORT:-50052}"

# Colors
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
BLUE='\033[0;34m'
NC='\033[0m'

log() { echo -e "${GREEN}[+]${NC} $1"; }
warn() { echo -e "${YELLOW}[!]${NC} $1"; }
error() { echo -e "${RED}[ERROR]${NC} $1"; exit 1; }
info() { echo -e "${BLUE}[i]${NC} $1"; }

# Parse command line arguments
while [[ $# -gt 0 ]]; do
    case $1 in
        --server-host) SERVER_HOST="$2"; shift 2 ;;
        --mcp-port) MCP_PORT="$2"; shift 2 ;;
        --certs-dir) CERTS_DIR="$2"; shift 2 ;;
        --output-dir) MCP_CONFIG_DIR="$2"; shift 2 ;;
        --help)
            echo "Usage: $0 [OPTIONS]"
            echo ""
            echo "Options:"
            echo "  --server-host HOST    Server hostname (default: localhost)"
            echo "  --mcp-port PORT       MCP port (default: 50052)"
            echo "  --certs-dir DIR       Certificate directory (default: ./certs)"
            echo "  --output-dir DIR      MCP config output directory (default: ./mcp-config)"
            echo "  -h, --help            Show this help"
            exit 0
            ;;
        *) error "Unknown option: $1" ;;
    esac
done

log "Moonbunny MCP Agent Setup"
echo "========================="
echo ""

# Create MCP config directory
mkdir -p "$MCP_CONFIG_DIR"

# Generate Claude Desktop MCP configuration
log "Generating Claude Desktop MCP configuration..."
cat > "$MCP_CONFIG_DIR/claude_desktop_config.json" << EOF
{
  "mcpServers": {
    "moonbunny": {
      "url": "http://${SERVER_HOST}:${MCP_PORT}",
      "transport": "sse",
      "env": {
        "MOONBUNNY_SERVER": "${SERVER_HOST}",
        "MOONBUNNY_PORT": "${MCP_PORT}"
      }
    }
  }
}
EOF

# Generate OpenCode MCP configuration (for this project)
log "Generating OpenCode MCP configuration..."
cat > "$PROJECT_ROOT/.opencode.json" << 'EOF'
{
  "$schema": "https://opencode.ai/config.json",
  "mcp": {
    "moonbunny": {
      "type": "sse",
      "url": "http://localhost:50052"
    }
  }
}
EOF

# Generate VS Code MCP configuration
log "Generating VS Code MCP configuration..."
mkdir -p "$PROJECT_ROOT/.vscode"
cat > "$PROJECT_ROOT/.vscode/mcp.json" << EOF
{
  "servers": {
    "moonbunny": {
      "url": "http://${SERVER_HOST}:${MCP_PORT}",
      "transport": "sse"
    }
  }
}
EOF

# Generate MCP tool documentation
log "Generating MCP tool documentation..."
cat > "$MCP_CONFIG_DIR/MOONBUNNY_MCP_TOOLS.md" << 'EOF'
# MoonBunny MCP Tools Reference

MoonBunny exposes the following tools via MCP (Model Context Protocol):

## System Tools

### system.execute
Execute a system command and return output.

**Parameters:**
- `command` (string, required): The command to execute

**Returns:**
- Command output or error message

**Example:**
```json
{
  "name": "system.execute",
  "arguments": {
    "command": "ls -la /tmp"
  }
}
```

### system.getenv
Get an environment variable value.

**Parameters:**
- `name` (string, required): Environment variable name

**Returns:**
- Variable value or error if not found

### system.getenvs
Get all environment variables.

**Parameters:** None

**Returns:**
- Object with all environment variables as key-value pairs

## File System Tools

### fs.read
Read file contents.

**Parameters:**
- `path` (string, required): File path to read

**Returns:**
- File contents as string

### fs.write
Write content to a file.

**Parameters:**
- `path` (string, required): File path to write
- `content` (string, required): Content to write

**Returns:**
- Success status

### fs.list
List directory contents.

**Parameters:**
- `path` (string, required): Directory path to list

**Returns:**
- Array of file/directory names

## Lua Execution Tools

### lua.execute
Execute Lua code in a sandbox.

**Parameters:**
- `code` (string, required): Lua code to execute

**Returns:**
- Execution result or error

### lua.execute_file
Execute a Lua script file.

**Parameters:**
- `path` (string, required): Path to Lua script

**Returns:**
- Script output or error

## Network Tools

### net.http_get
Perform HTTP GET request.

**Parameters:**
- `url` (string, required): URL to fetch
- `headers` (object, optional): HTTP headers

**Returns:**
- Response body

### net.http_post
Perform HTTP POST request.

**Parameters:**
- `url` (string, required): URL to post to
- `body` (string, required): Request body
- `headers` (object, optional): HTTP headers

**Returns:**
- Response body

### net.dns_lookup
Perform DNS lookup.

**Parameters:**
- `domain` (string, required): Domain to resolve

**Returns:**
- IP address

## Utility Tools

### util.json_parse
Parse JSON string.

**Parameters:**
- `json_string` (string, required): JSON to parse

**Returns:**
- Parsed object

### util.json_stringify
Convert object to JSON string.

**Parameters:**
- `object` (object, required): Object to stringify

**Returns:**
- JSON string

### util.base64_encode
Base64 encode a string.

**Parameters:**
- `input` (string, required): String to encode

**Returns:**
- Base64 encoded string

### util.base64_decode
Base64 decode a string.

**Parameters:**
- `input` (string, required): Base64 string to decode

**Returns:**
- Decoded string

## Usage Examples

### Example 1: Execute System Command
```json
{
  "jsonrpc": "2.0",
  "id": 1,
  "method": "tools/call",
  "params": {
    "name": "system.execute",
    "arguments": {
      "command": "uname -a"
    }
  }
}
```

### Example 2: Read a File
```json
{
  "jsonrpc": "2.0",
  "id": 2,
  "method": "tools/call",
  "params": {
    "name": "fs.read",
    "arguments": {
      "path": "/etc/hostname"
    }
  }
}
```

### Example 3: Execute Lua Code
```json
{
  "jsonrpc": "2.0",
  "id": 3,
  "method": "tools/call",
  "params": {
    "name": "lua.execute",
    "arguments": {
      "code": "return 2 + 2"
    }
  }
}
```
EOF

# Generate quick reference card
log "Generating quick reference card..."
cat > "$MCP_CONFIG_DIR/QUICK_REFERENCE.txt" << EOF
MoonBunny MCP Quick Reference
==============================

Server URL: http://${SERVER_HOST}:${MCP_PORT}
Transport: SSE (Server-Sent Events)

Available Tool Categories:
  - System:    execute, getenv, getenvs
  - File I/O:  fs.read, fs.write, fs.list
  - Lua:       lua.execute, lua.execute_file
  - Network:   net.http_get, net.http_post, net.dns_lookup
  - Utility:   util.json_parse, util.json_stringify, util.base64_encode, util.base64_decode

Test Connection:
  curl -s http://${SERVER_HOST}:${MCP_PORT}/ | head -c 200

List Tools:
  curl -s -X POST http://${SERVER_HOST}:${MCP_PORT}/ \\
    -H "Content-Type: application/json" \\
    -d '{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}'

Call a Tool:
  curl -s -X POST http://${SERVER_HOST}:${MCP_PORT}/ \\
    -H "Content-Type: application/json" \\
    -d '{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"system.execute","arguments":{"command":"echo Hello"}}}'

Configuration Files Generated:
  - Claude Desktop: claude_desktop_config.json
  - OpenCode:       .opencode.json
  - VS Code:        .vscode/mcp.json
EOF

# Show summary
log "MCP agent configuration complete!"
echo ""
echo "Configuration files generated in: $MCP_CONFIG_DIR"
echo ""
echo "To configure Claude Desktop:"
echo "  1. Copy claude_desktop_config.json to:"
echo "     macOS: ~/Library/Application Support/Claude/claude_desktop_config.json"
echo "     Windows: %APPDATA%\\Claude\\claude_desktop_config.json"
echo "     Linux: ~/.config/Claude/claude_desktop_config.json"
echo ""
echo "To configure OpenCode (this project):"
echo "  .opencode.json has been created in the project root"
echo ""
echo "To configure VS Code:"
echo "  .vscode/mcp.json has been created in the project root"
echo ""
echo "Quick test:"
echo "  curl -s http://${SERVER_HOST}:${MCP_PORT}/ | head -c 200"
