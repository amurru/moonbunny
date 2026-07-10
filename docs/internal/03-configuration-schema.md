# Configuration Schema

## Overview
This document defines the complete configuration schema for Moonbunny, including all options, their types, defaults, and validation rules.

## Configuration File Format
Moonbunny uses YAML configuration files. The configuration is loaded from `/etc/moonbunny/config.yaml` by default, but can be overridden via command-line flags.

## Complete Configuration Schema

```yaml
# Moonbunny Configuration File

# Server configuration
server:
  # Host and port for gRPC server
  host: "0.0.0.0"
  grpc_port: 50051

  # Host and port for MCP (SSE) server
  mcp_host: "0.0.0.0"
  mcp_port: 8080

  # Host and port for HTTP/health endpoint
  http_host: "0.0.0.0"
  http_port: 8081

  # Server metadata
  name: "moonbunny"
  environment: "production" # development, staging, production
  region: "us-east-1"

  # Server timeouts
  shutdown_timeout: 30s
  read_timeout: 30s
  write_timeout: 30s
  idle_timeout: 60s

# Lua engine configuration
lua:
  # VM pool configuration
  vm_pool:
    min_size: 2           # Minimum VMs to keep in pool
    max_size: 50          # Maximum VMs to allow
    idle_timeout: 300s    # Idle VMs are released after this time
    max_lifetime: 3600s    # Max lifetime of a VM before recreation
    acquire_timeout: 30s   # Timeout when acquiring a VM from pool

  # Script storage configuration
  scripts:
    path: "/var/lib/moonbunny/scripts"  # Path to script directory
    hot_reload: true                     # Auto-reload scripts on file change
    watch_interval: 5s                   # Interval for checking file changes
    cache_enabled: true                  # Enable bytecode caching
    cache_size: 100                      # Max cached scripts

  # Module configuration
  modules:
    # Built-in modules to load
    builtin:
      - "string"
      - "table"
      - "math"
      - "os"
      - "io"  # Restricted version

    # Custom Go modules to expose to Lua
    custom:
      - name: "http"
        package: "shodow/moonbunny/pkg/lua/modules/http"
        enabled: true

      - name: "crypto"
        package: "shodow/moonbunny/pkg/lua/modules/crypto"
        enabled: true

      - name: "system"
        package: "shodow/moonbunny/pkg/lua/modules/system"
        enabled: true

      - name: "network"
        package: "shodow/moonbunny/pkg/lua/modules/network"
        enabled: false  # Disabled by default for security

# Security configuration
security:
  # Authentication settings
  authentication:
    enabled: true
    providers:
      - type: "jwt"          # JWT token authentication
        enabled: true
        secret: "${JWT_SECRET}"  # Can use env vars
        issuer: "moonbunny"
        expiry_hours: 24

      - type: "mtls"         # Mutual TLS authentication
        enabled: false       # Disabled by default
        ca_cert_path: "/etc/moonbunny/ssl/ca.crt"
        client_cert_path: "/etc/moonbunny/ssl/client.crt"
        client_key_path: "/etc/moonbunny/ssl/client.key"

      - type: "apikey"       # API key authentication
        enabled: false       # Disabled by default
        header_name: "X-API-Key"
        keys:
          - name: "admin"
            key: "${API_KEY_ADMIN}"
            roles: ["admin"]

      - type: "basic"        # Basic auth (dev only!)
        enabled: false
        username: "admin"
        password: "changeme"

  # Authorization settings (RBAC)
  authorization:
    enabled: true
    default_role: "read-only"
    roles:
      admin:
        description: "Full system access"
        permissions:
          - "*:*"  # All resources, all actions

      operator:
        description: "Can execute scripts and view status"
        permissions:
          - "scripts:read"
          - "scripts:execute"
          - "status:read"
          - "tools:read"

      developer:
        description: "Can load/unload/execute scripts"
        permissions:
          - "scripts:*"
          - "tools:*"
          - "executions:read"

      read-only:
        description: "Read-only access"
        permissions:
          - "scripts:read"
          - "status:read"
          - "tools:read"

  # Sandbox configuration
  sandbox:
    enabled: true
    default_policy: "default"
    policies_path: "/etc/moonbunny/policies"
    policies:
      default:
        description: "Default security policy"
        allowed_modules:
          - "string"
          - "table"
          - "math"
          - "http"
          - "crypto"
        blocked_modules:
          - "os.execute"
          - "os.remove"
          - "os.rename"
          - "io.open"
          - "package.loadlib"
          - "debug"
        max_execution_time: 30s
        max_memory_mb: 128
        max_file_operations: 100
        network_access: false
        debug_access: false

      unrestricted:
        description: "Unrestricted policy (admin only)"
        allowed_modules:
          - "*"
        max_execution_time: 300s
        max_memory_mb: 512
        network_access: true
        debug_access: true

      strict:
        description: "Strict policy for untrusted scripts"
        allowed_modules:
          - "string"
          - "table"
          - "math"
        max_execution_time: 10s
        max_memory_mb: 64
        network_access: false
        debug_access: false

  # TLS configuration
  tls:
    enabled: false  # Enable for production
    cert_path: "/etc/moonbunny/ssl/server.crt"
    key_path: "/etc/moonbunny/ssl/server.key"
    ca_cert_path: "/etc/moonbunny/ssl/ca.crt"
    min_version: "TLS1.2"
    max_version: "TLS1.3"
    cipher_suites:
      - "TLS_ECDHE_ECDSA_WITH_AES_256_GCM_SHA384"
      - "TLS_ECDHE_RSA_WITH_AES_256_GCM_SHA384"

# MCP configuration
mcp:
  enabled: true

  # SSE configuration
  sse:
    heartbeat_interval: 15s    # Heartbeat interval for keepalive
    reconnect_timeout: 30s    # Time to wait before reconnect
    max_connections: 100      # Max concurrent SSE connections
    read_timeout: 60s
    write_timeout: 60s

  # Tool configuration
  tools:
    auto_discover: true       # Auto-discover tools from Lua scripts
    scan_interval: 10s        # Interval for scanning for new tools
    default_timeout: 30s      # Default timeout for tool execution

    # Tool categories
    categories:
      - name: "reconnaissance"
        description: "Network reconnaissance tools"
      - name: "scanning"
        description: "Vulnerability scanning tools"
      - name: "exploitation"
        description: "Exploitation tools"
      - name: "post-exploitation"
        description: "Post-exploitation tools"

  # JSON-RPC configuration
  jsonrpc:
    max_request_size: 10485760  # 10MB
    max_response_size: 10485760 # 10MB
    batch_requests: false       # Support batch requests

# Logging configuration
logging:
  level: "info"  # debug, info, warn, error, fatal
  format: "json" # json, text

  # Log output
  output:
    type: "stdout"  # stdout, stderr, file, syslog
    path: "/var/log/moonbunny/moonbunny.log"
    max_size: 100    # MB
    max_age: 30      # days
    max_backups: 10
    compress: true

  # Structured logging fields
  fields:
    server_name: "moonbunny"
    environment: "${ENVIRONMENT:production}"
    version: "${VERSION:1.0.0}"

  # Log sampling (reduce high-frequency logs)
  sampling:
    enabled: true
    interval: 1s
    initial: 100
    thereafter: 10

# Metrics configuration
metrics:
  enabled: true

  # Prometheus metrics
  prometheus:
    enabled: true
    path: "/metrics"
    port: 9090
    namespace: "moonbunny"

    # Metrics configuration
    buckets:
      # Histogram buckets for duration metrics
      duration:
        - 0.001   # 1ms
        - 0.005   # 5ms
        - 0.01    # 10ms
        - 0.05    # 50ms
        - 0.1     # 100ms
        - 0.5     # 500ms
        - 1.0     # 1s
        - 5.0     # 5s
        - 10.0    # 10s

      # Histogram buckets for size metrics (bytes)
      size:
        - 1024     # 1KB
        - 10240    # 10KB
        - 102400   # 100KB
        - 1048576  # 1MB
        - 10485760 # 10MB

  # Custom metrics to track
  custom:
    - name: "script_executions_total"
      type: "counter"
      help: "Total number of script executions"

    - name: "script_execution_duration_seconds"
      type: "histogram"
      help: "Script execution duration"

    - name: "vm_pool_size"
      type: "gauge"
      help: "Current VM pool size"

    - name: "active_sse_connections"
      type: "gauge"
      help: "Number of active SSE connections"

# Tracing configuration
tracing:
  enabled: false  # Enable in production

  # OpenTelemetry configuration
  opentelemetry:
    enabled: true
    service_name: "moonbunny"
    service_version: "${VERSION:1.0.0}"

    # Exporter
    exporter:
      type: "jaeger"  # jaeger, otlp, zipkin
      endpoint: "http://localhost:14268/api/traces"
      headers:
        "X-Custom-Header": "value"

    # Sampling
    sampler:
      type: "traceidratio"  # traceidratio, always, never, parentbased
      ratio: 0.1            # 10% sampling

    # Propagation
    propagation: "tracecontext,baggage"

# Resource limits
limits:
  # Server-wide limits
  server:
    max_memory_mb: 4096
    max_goroutines: 10000
    max_connections: 1000

  # Execution limits
  execution:
    max_concurrent_executions: 100
    max_queue_size: 1000
    default_timeout: 30s
    max_timeout: 300s

  # Script limits
  script:
    max_size_bytes: 1048576    # 1MB max script size
    max_total_scripts: 1000   # Max scripts in memory

# Rate limiting
rate_limiting:
  enabled: true
  algorithm: "token-bucket"  # token-bucket, leaky-bucket, sliding-window

  # Per-IP rate limits
  ip:
    enabled: true
    requests_per_second: 100
    burst: 200

  # Per-user rate limits
  user:
    enabled: true
    requests_per_second: 50
    burst: 100
    exempt_roles:
      - "admin"

  # Per-endpoint rate limits
  endpoint:
    - pattern: "/v1/execute"
      rps: 10
      burst: 20

    - pattern: "/v1/scripts"
      rps: 50
      burst: 100

# Database configuration (optional, for persistence)
database:
  enabled: false
  type: "sqlite"  # sqlite, postgresql, mysql

  # SQLite configuration
  sqlite:
    path: "/var/lib/moonbunny/moonbunny.db"

  # PostgreSQL configuration
  postgresql:
    host: "localhost"
    port: 5432
    database: "moonbunny"
    username: "moonbunny"
    password: "${DB_PASSWORD}"
    ssl_mode: "disable"
    max_connections: 10
    max_idle_connections: 5
    connection_max_lifetime: 3600s

  # MySQL configuration
  mysql:
    host: "localhost"
    port: 3306
    database: "moonbunny"
    username: "moonbunny"
    password: "${DB_PASSWORD}"
    max_connections: 10
    max_idle_connections: 5

# Cache configuration
cache:
  # Script bytecode cache
  scripts:
    enabled: true
    type: "memory"  # memory, redis
    ttl: 3600s
    max_size: 1000

  # Redis cache (if type is redis)
  redis:
    enabled: false
    host: "localhost"
    port: 6379
    password: "${REDIS_PASSWORD}"
    db: 0

# Feature flags
features:
  # Experimental features
  experimental:
    async_execution: false
    distributed_execution: false
    script_signing: false

  # Beta features
  beta:
    tool_marketplace: false
    script_templates: false

  # Deprecated features
  deprecated:
    legacy_api: false

# Advanced configuration
advanced:
  # Go runtime configuration
  runtime:
    GOMAXPROCS: 0  # 0 = number of CPUs
    GOGC: 100      # Garbage collection target percentage

  # gRPC configuration
  grpc:
    max_message_size: 10485760  # 10MB
    max_receive_message_size: 10485760
    max_send_message_size: 10485760
    connection_timeout: 30s
    keepalive:
      time: 10s
      timeout: 5s
      permit_without_stream: true
      max_connection_idle: 5m
      max_connection_age: 10m

  # HTTP server configuration
  http:
    read_header_timeout: 10s
    max_header_bytes: 1048576  # 1MB

  # Profiling (dev only)
  profiling:
    enabled: false
    pprof_port: 6060
    trace_enabled: false

# Environment-specific overrides
# These override the above values based on environment
environments:
  development:
    server:
      environment: "development"
    logging:
      level: "debug"
      format: "text"
    security:
      authentication:
        providers:
          - type: "basic"
            enabled: true
    advanced:
      profiling:
        enabled: true

  staging:
    server:
      environment: "staging"
    logging:
      level: "info"
    security:
      tls:
        enabled: true
    tracing:
      enabled: true

  production:
    server:
      environment: "production"
    logging:
      level: "info"
      format: "json"
    security:
      tls:
        enabled: true
      authentication:
        providers:
          - type: "jwt"
            enabled: true
          - type: "mtls"
            enabled: true
    tracing:
      enabled: true
    metrics:
      prometheus:
        enabled: true
```

## Configuration Validation Rules

### 1. Port Validation
- Must be between 1 and 65535
- gRPC, MCP, and HTTP ports must be unique
- Cannot be reserved ports (0, 1024+ typically requires root)

### 2. Path Validation
- All file paths must be absolute or relative to working directory
- Script path must be readable
- TLS cert/key files must exist if TLS is enabled

### 3. Resource Limits
- max_size must be > min_size for VM pool
- Memory limits must be positive and reasonable
- Timeouts must be > 0

### 4. Security Validation
- At least one authentication provider must be enabled
- JWT secret must be set if JWT is enabled
- TLS certs must exist if TLS is enabled

### 5. Feature Flags
- Experimental features should not be enabled in production
- Deprecated features should not be enabled

## Environment Variables

Moonbunny supports environment variable substitution in the config file:
- `${VAR_NAME}` - Required variable (fails if not set)
- `${VAR_NAME:default}` - Optional variable with default

Common environment variables:
- `MOONBUNNY_CONFIG` - Path to config file
- `MOONBUNNY_ENVIRONMENT` - Environment (development, staging, production)
- `JWT_SECRET` - JWT secret key
- `API_KEY_ADMIN` - Admin API key
- `DB_PASSWORD` - Database password
- `REDIS_PASSWORD` - Redis password

## Command-Line Flags

```
moonbunner [flags]

Flags:
  -c, --config string        Path to config file (default "/etc/moonbunny/config.yaml")
  -e, --environment string   Environment (development, staging, production) (default "production")
  -v, --version              Show version and exit
  -h, --help                 Show help and exit

Server flags:
  --grpc-port int            gRPC server port (default 50051)
  --mcp-port int             MCP server port (default 8080)
  --http-port int            HTTP server port (default 8081)
  --host string              Server host (default "0.0.0.0")

Lua flags:
  --scripts-path string      Path to scripts directory
  --vm-pool-size int         VM pool size

Security flags:
  --jwt-secret string        JWT secret key
  --enable-tls               Enable TLS
  --tls-cert string          TLS certificate path
  --tls-key string           TLS key path

Logging flags:
  --log-level string         Log level (debug, info, warn, error)
  --log-format string        Log format (json, text)

Metrics flags:
  --enable-metrics           Enable metrics
  --metrics-port int         Metrics port (default 9090)
```

## Configuration Hierarchy

Configuration is loaded in the following order (higher priority overrides lower):
1. Default values (embedded in binary)
2. Config file (YAML)
3. Environment variables
4. Command-line flags

## Hot Reload

Moonbunny supports hot reloading of certain configuration sections:
- Logging configuration
- Metrics configuration
- Feature flags (some)

To trigger hot reload:
```bash
kill -HUP <pid>
```

Or via API:
```bash
curl -X POST http://localhost:8081/v1/admin/reload-config
```

## Configuration Schema Version

Current schema version: 1.0.0

Breaking changes will increment the major version.

---

*Document Version: 1.0*
*Last Updated: 2025-01-25*
