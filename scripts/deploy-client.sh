#!/usr/bin/env bash
# deploy-client.sh - Configure client for moonbunny gRPC and MCP connections
# Sets up client certificates and connection configuration

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PROJECT_ROOT="${PROJECT_ROOT:-$SCRIPT_DIR/..}"
CERTS_DIR="${CERTS_DIR:-$PROJECT_ROOT/certs}"
CLIENT_CONFIG_DIR="${CLIENT_CONFIG_DIR:-$PROJECT_ROOT/client-config}"
SERVER_HOST="${SERVER_HOST:-localhost}"
GRPC_PORT="${GRPC_PORT:-50051}"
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
        --grpc-port) GRPC_PORT="$2"; shift 2 ;;
        --mcp-port) MCP_PORT="$2"; shift 2 ;;
        --certs-dir) CERTS_DIR="$2"; shift 2 ;;
        --config-dir) CLIENT_CONFIG_DIR="$2"; shift 2 ;;
        --help)
            echo "Usage: $0 [OPTIONS]"
            echo ""
            echo "Options:"
            echo "  --server-host HOST    Server hostname (default: localhost)"
            echo "  --grpc-port PORT      gRPC port (default: 50051)"
            echo "  --mcp-port PORT       MCP port (default: 50052)"
            echo "  --certs-dir DIR       Certificate directory (default: ./certs)"
            echo "  --config-dir DIR      Client config output directory (default: ./client-config)"
            echo "  -h, --help            Show this help"
            exit 0
            ;;
        *) error "Unknown option: $1" ;;
    esac
done

log "Moonbunny Client Configuration"
echo "=============================="
echo ""

# Check for required certificates
[ -f "$CERTS_DIR/client.crt" ] || error "Client certificate not found: $CERTS_DIR/client.crt"
[ -f "$CERTS_DIR/client.key" ] || error "Client key not found: $CERTS_DIR/client.key"
[ -f "$CERTS_DIR/ca.crt" ] || error "CA certificate not found: $CERTS_DIR/ca.crt"

# Create client config directory
mkdir -p "$CLIENT_CONFIG_DIR"

# Generate gRPC client config
log "Generating gRPC client configuration..."
cat > "$CLIENT_CONFIG_DIR/grpc-client.json" << EOF
{
  "server": {
    "host": "$SERVER_HOST",
    "port": $GRPC_PORT,
    "tls": {
      "enabled": true,
      "cert": "$CERTS_DIR/client.crt",
      "key": "$CERTS_DIR/client.key",
      "ca": "$CERTS_DIR/ca.crt",
      "server_name": "moonbunny-server"
    }
  }
}
EOF

# Generate MCP client config
log "Generating MCP client configuration..."
cat > "$CLIENT_CONFIG_DIR/mcp-client.json" << EOF
{
  "server": {
    "url": "http://$SERVER_HOST:$MCP_PORT",
    "transport": "sse",
    "tls": {
      "enabled": false
    },
    "timeout": 30000
  }
}
EOF

# Generate test script for gRPC
log "Generating gRPC test script..."
cat > "$CLIENT_CONFIG_DIR/test-grpc.sh" << 'TESTEOF'
#!/usr/bin/env bash
# Test gRPC connection to moonbunny server
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
CERTS_DIR="${CERTS_DIR:-$SCRIPT_DIR/../certs}"

echo "Testing gRPC connection..."
echo ""

# Test with grpcurl if available
if command -v grpcurl >/dev/null 2>&1; then
    echo "Listing services:"
    grpcurl -insecure \
        -cert "$CERTS_DIR/client.crt" \
        -key "$CERTS_DIR/client.key" \
        -cacert "$CERTS_DIR/ca.crt" \
        localhost:50051 list
    
    echo ""
    echo "Server reflection:"
    grpcurl -insecure \
        -cert "$CERTS_DIR/client.crt" \
        -key "$CERTS_DIR/client.key" \
        -cacert "$CERTS_DIR/ca.crt" \
        localhost:50051 grpc.reflection.v1alpha.ServerReflection/ServerReflectionInfo
else
    echo "grpcurl not installed. Install with:"
    echo "  brew install grpcurl"
    echo ""
    echo "Or test with curl:"
    echo "  curl -v --cert $CERTS_DIR/client.crt --key $CERTS_DIR/client.key --cacert $CERTS_DIR/ca.crt https://localhost:50051"
fi
TESTEOF
chmod +x "$CLIENT_CONFIG_DIR/test-grpc.sh"

# Generate test script for MCP
log "Generating MCP test script..."
cat > "$CLIENT_CONFIG_DIR/test-mcp.sh" << 'TESTEOF'
#!/usr/bin/env bash
# Test MCP connection to moonbunny server
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

echo "Testing MCP connection..."
echo ""

# Test SSE endpoint
echo "1. Testing SSE endpoint..."
curl -s -N "http://localhost:50052/" &
CURL_PID=$!
sleep 2
kill $CURL_PID 2>/dev/null || true

echo ""
echo "2. Testing tools/list..."
RESPONSE=$(curl -s -X POST "http://localhost:50052/" \
    -H "Content-Type: application/json" \
    -d '{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}')
echo "Response: $RESPONSE" | head -c 500
echo ""

echo ""
echo "3. Testing tools/call..."
RESPONSE=$(curl -s -X POST "http://localhost:50052/" \
    -H "Content-Type: application/json" \
    -d '{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"system.execute","arguments":{"command":"echo Hello from MCP!"}}}')
echo "Response: $RESPONSE" | head -c 500
echo ""
TESTEOF
chmod +x "$CLIENT_CONFIG_DIR/test-mcp.sh"

# Generate connection info
log "Generating connection info..."
cat > "$CLIENT_CONFIG_DIR/connection-info.txt" << EOF
Moonbunny Client Connection Information
=======================================

Server: $SERVER_HOST

gRPC Connection:
  Endpoint: $SERVER_HOST:$GRPC_PORT
  TLS: mTLS enabled
  Client Cert: $CERTS_DIR/client.crt
  Client Key: $CERTS_DIR/client.key
  CA Cert: $CERTS_DIR/ca.crt

MCP Connection:
  Endpoint: http://$SERVER_HOST:$MCP_PORT
  Transport: SSE
  Path: /

Test Commands:
  gRPC: $CLIENT_CONFIG_DIR/test-grpc.sh
  MCP:  $CLIENT_CONFIG_DIR/test-mcp.sh

Environment Variables for Clients:
  export MOONBUNNY_GRPC_HOST=$SERVER_HOST
  export MOONBUNNY_GRPC_PORT=$GRPC_PORT
  export MOONBUNNY_MCP_HOST=$SERVER_HOST
  export MOONBUNNY_MCP_PORT=$MCP_PORT
  export MOONBUNNY_CLIENT_CERT=$CERTS_DIR/client.crt
  export MOONBUNNY_CLIENT_KEY=$CERTS_DIR/client.key
  export MOONBUNNY_CA_CERT=$CERTS_DIR/ca.crt
EOF

# Verify connection info
log "Client configuration generated in: $CLIENT_CONFIG_DIR"
echo ""
cat "$CLIENT_CONFIG_DIR/connection-info.txt"

echo ""
log "To test the connection:"
echo "  1. Start the server: ./scripts/deploy-server.sh"
echo "  2. Run gRPC test:    $CLIENT_CONFIG_DIR/test-grpc.sh"
echo "  3. Run MCP test:     $CLIENT_CONFIG_DIR/test-mcp.sh"
