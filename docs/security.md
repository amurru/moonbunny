# Security

## Threat Model

Moonbunny is an intelligence security spearhead tool. The Lua engine
**intentionally grants full system access** to scripts -- shell execution,
unrestricted file I/O, network access, environment variable manipulation.
This is a design choice, not a vulnerability.

The security boundary is enforced at the **transport layer**, not within the
Lua VM.

## Transport Security (mTLS)

Mutual TLS (mTLS) is the primary access control mechanism. When enabled, every
gRPC connection must present a client certificate signed by the configured CA.

### Configuration

```json
{
  "auth": {
    "mtls": {
      "enabled": true,
      "cert_file": "certs/server.crt",
      "key_file": "certs/server.key",
      "ca_cert_file": "certs/ca.crt"
    }
  }
}
```

### Certificate Generation

The built-in `-gen-cert` flag generates a self-signed CA and a server
certificate:

```bash
./bin/moonbunny -gen-cert
# Creates: certs/ca.crt, certs/ca.key, certs/server.crt, certs/server.key
```

The server certificate is issued by SHA-256 fingerprint (no CA pool) and is
valid for `localhost` and `127.0.0.1`. For production deployments, regenerate
with the appropriate Subject Alternative Names (SANs).

Clients must present a certificate signed by the same CA. This ensures only
authorised clients can invoke scripts.

### MCP Endpoint

The MCP Streamable HTTP endpoint (`/mcp`) serves on a separate port and supports
optional mutual TLS, configured independently of the gRPC mTLS settings. Enable
it with `mcp.mtls.enabled` and the cert/key/CA paths. With mTLS off, place the
endpoint behind a reverse proxy (nginx, Caddy) or restrict to localhost.

### Authentication Flow

```
Client                        Server
  │                               │
  │── TCP Connect ──────────────>│
  │                               │
  │<── Server Hello + Cert ──────│
  │                               │
  │── Client Cert ──────────────>│
  │                               │
  │── ValidateClientCert ───────>│  pkg/certs
  │    (CA signature check)      │
  │                               │
  │<── mTLS established ─────────│
  │                               │
  │── gRPC Request ─────────────>│
  │                               │
  │── ValidateContext ──────────>│  Validates cert CN/SAN
  │                               │
  │<── Handler Response ─────────│
```

## Script Security

All loaded and executed scripts are **trusted**. Security practices:

1. **Load only trusted scripts** -- scripts have full system access
2. **Validate before load** -- use `ScriptService.Validate` or
   `xiaotu validate` to check script syntax
3. **Audit tool registrations** -- registered tools surface in MCP
   `tools/list` and are callable by name; review what you expose
4. **Set resource limits** -- configure `lua.max_memory_mb` and
   `lua.timeout_seconds` to prevent runaway scripts

## Remote Logging Security

The UDP logger sends JSON-encoded log entries to a remote endpoint. Logs
are sent in cleartext. Consider these mitigations:

- Use a local UDP collector that forwards over TLS
- Restrict the admin endpoint to a private network
- Do not log sensitive data (the admin endpoint is not authenticated)

## Configuration Integrity

The MBXC embedded config format includes a CRC32 checksum over the JSON
payload. The binary validates the checksum at startup:

```
Startup error codes:
  1  no embedded config found
  2  config data invalid
  3  CRC32 checksum mismatch
```

## Best Practices

1. **Always enable mTLS** in production deployments
2. **Regenerate certificates** with production SANs
3. **Place MCP behind a reverse proxy** with TLS termination
4. **Limit network access** to the moonbunny host (firewall, security groups)
5. **Audit registered tools** regularly -- they are callable via MCP
6. **Set resource limits** on the Lua engine (`max_memory_mb`, `timeout_seconds`)
7. **Use the remote logger** to monitor execution in production
8. **Validate scripts before loading** them

## References

- [OWASP Transport Layer Protection](https://owasp.org/www-project-transport-layer-protection/)
- [Cloudflare TLS guide](https://www.cloudflare.com/learning/ssl/transport-layer-security-tls/)
