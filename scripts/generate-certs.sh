#!/usr/bin/env bash
# generate-certs.sh - Generate mTLS certificates for moonbunny server and client
# Creates: ca.crt, server.crt, server.key, client.crt, client.key in ./certs/

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
CERTS_DIR="${CERTS_DIR:-$SCRIPT_DIR/../certs}"
DAYS_VALID="${DAYS_VALID:-365}"
KEY_SIZE="${KEY_SIZE:-256}"  # P-256

# Colors
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
NC='\033[0m'

log() { echo -e "${GREEN}[+]${NC} $1"; }
warn() { echo -e "${YELLOW}[!]${NC} $1"; }
error() { echo -e "${RED}[ERROR]${NC} $1"; exit 1; }

# Check for required tools
command -v openssl >/dev/null 2>&1 || error "openssl not found. Install openssl first."

# Parse arguments
SERVER_CN="${SERVER_CN:-moonbunny-server}"
SERVER_SAN="${SERVER_SAN:-DNS:localhost,DNS:127.0.0.1,IP:127.0.0.1}"
CLIENT_CN="${CLIENT_CN:-moonbunny-client}"
CA_CN="${CA_CN:-moonbunny-ca}"
FORCE="${FORCE:-false}"

# Parse command line arguments
while [[ $# -gt 0 ]]; do
    case $1 in
        --server-cn) SERVER_CN="$2"; shift 2 ;;
        --server-san) SERVER_SAN="$2"; shift 2 ;;
        --client-cn) CLIENT_CN="$2"; shift 2 ;;
        --ca-cn) CA_CN="$2"; shift 2 ;;
        --days) DAYS_VALID="$2"; shift 2 ;;
        --certs-dir) CERTS_DIR="$2"; shift 2 ;;
        --force) FORCE=true; shift ;;
        -h|--help)
            echo "Usage: $0 [OPTIONS]"
            echo ""
            echo "Options:"
            echo "  --server-cn CN       Server Common Name (default: moonbunny-server)"
            echo "  --server-san SANs    Server Subject Alternative Names (default: DNS:localhost,DNS:127.0.0.1,IP:127.0.0.1)"
            echo "  --client-cn CN       Client Common Name (default: moonbunny-client)"
            echo "  --ca-cn CN           CA Common Name (default: moonbunny-ca)"
            echo "  --days DAYS          Certificate validity in days (default: 365)"
            echo "  --certs-dir DIR      Output directory (default: ./certs)"
            echo "  --force              Overwrite existing certificates"
            echo "  -h, --help           Show this help"
            exit 0
            ;;
        *) error "Unknown option: $1" ;;
    esac
done

# Create certs directory
mkdir -p "$CERTS_DIR"

# Check if certs exist
if [ -f "$CERTS_DIR/ca.crt" ] && [ "$FORCE" = false ]; then
    warn "Certificates already exist in $CERTS_DIR. Use --force to regenerate."
    exit 0
fi

log "Generating mTLS certificates in $CERTS_DIR"
log "  CA CN: $CA_CN"
log "  Server CN: $SERVER_CN"
log "  Server SANs: $SERVER_SAN"
log "  Client CN: $CLIENT_CN"
log "  Valid for: $DAYS_VALID days"

# Generate CA key and certificate
log "Generating CA key and certificate..."
openssl ecparam -genkey -name prime256v1 -noout -out "$CERTS_DIR/ca.key"
openssl req -new -x509 -key "$CERTS_DIR/ca.key" -out "$CERTS_DIR/ca.crt" \
    -days "$DAYS_VALID" -sha256 \
    -subj "/C=US/ST=California/L=SanFrancisco/O=MoonBunny/CN=$CA_CN"

# Generate server key and CSR
log "Generating server key and CSR..."
openssl ecparam -genkey -name prime256v1 -noout -out "$CERTS_DIR/server.key"
openssl req -new -key "$CERTS_DIR/server.key" -out "$CERTS_DIR/server.csr" \
    -subj "/C=US/ST=California/L=SanFrancisco/O=MoonBunny/CN=$SERVER_CN"

# Create server extensions file for SANs
cat > "$CERTS_DIR/server.ext" << EOF
authorityKeyIdentifier=keyid,issuer
basicConstraints=CA:FALSE
keyUsage=digitalSignature,keyEncipherment
extendedKeyUsage=serverAuth
subjectAltName=$SERVER_SAN
EOF

# Sign server certificate with CA
log "Signing server certificate..."
openssl x509 -req -in "$CERTS_DIR/server.csr" -CA "$CERTS_DIR/ca.crt" -CAkey "$CERTS_DIR/ca.key" \
    -CAcreateserial -out "$CERTS_DIR/server.crt" -days "$DAYS_VALID" -sha256 \
    -extfile "$CERTS_DIR/server.ext"

# Generate client key and CSR
log "Generating client key and CSR..."
openssl ecparam -genkey -name prime256v1 -noout -out "$CERTS_DIR/client.key"
openssl req -new -key "$CERTS_DIR/client.key" -out "$CERTS_DIR/client.csr" \
    -subj "/C=US/ST=California/L=SanFrancisco/O=MoonBunny/CN=$CLIENT_CN"

# Create client extensions file
cat > "$CERTS_DIR/client.ext" << EOF
authorityKeyIdentifier=keyid,issuer
basicConstraints=CA:FALSE
keyUsage=digitalSignature
extendedKeyUsage=clientAuth
EOF

# Sign client certificate with CA
log "Signing client certificate..."
openssl x509 -req -in "$CERTS_DIR/client.csr" -CA "$CERTS_DIR/ca.crt" -CAkey "$CERTS_DIR/ca.key" \
    -CAcreateserial -out "$CERTS_DIR/client.crt" -days "$DAYS_VALID" -sha256 \
    -extfile "$CERTS_DIR/client.ext"

# Clean up CSR and ext files
rm -f "$CERTS_DIR/"*.csr "$CERTS_DIR/"*.ext "$CERTS_DIR/"*.srl

# Set permissions
chmod 600 "$CERTS_DIR/ca.key" "$CERTS_DIR/server.key" "$CERTS_DIR/client.key"
chmod 644 "$CERTS_DIR/ca.crt" "$CERTS_DIR/server.crt" "$CERTS_DIR/client.crt"

# Verify certificates
log "Verifying certificates..."
openssl verify -CAfile "$CERTS_DIR/ca.crt" "$CERTS_DIR/server.crt" >/dev/null 2>&1 || error "Server cert verification failed"
openssl verify -CAfile "$CERTS_DIR/ca.crt" "$CERTS_DIR/client.crt" >/dev/null 2>&1 || error "Client cert verification failed"

# Show certificate details
echo ""
log "Certificate details:"
echo "  CA:       $CERTS_DIR/ca.crt"
echo "  Server:   $CERTS_DIR/server.crt"
echo "  Client:   $CERTS_DIR/client.crt"
echo ""
log "Server certificate subject:"
openssl x509 -in "$CERTS_DIR/server.crt" -noout -subject
log "Server certificate SANs:"
openssl x509 -in "$CERTS_DIR/server.crt" -noout -text | grep -A1 "Subject Alternative Name"
log "Client certificate subject:"
openssl x509 -in "$CERTS_DIR/client.crt" -noout -subject

echo ""
log "Certificates generated successfully in $CERTS_DIR"
