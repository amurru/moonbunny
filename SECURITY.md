# Moonbunny Security Guide

This document provides security best practices and guidelines for moonbunny development.

## Security Principles

1. **Zero Trust**: Never trust user input or external data
2. **Defense in Depth**: Implement multiple security layers
3. **Least Privilege**: Give minimal necessary permissions
4. **Fail Securely**: Default to deny, not allow
5. **Audit Everything**: Log all security-relevant events

## Authentication and Authorization

### mTLS Authentication

```go
// Certificate validation
func (m *AuthManager) ValidateClientCert(cert *x509.Certificate) error {
    // Check certificate chain
    if len(cert.AuthorityKeyId) == 0 {
        return fmt.Errorf("certificate missing authority key identifier")
    }

    // Check expiration
    if time.Now().After(cert.NotAfter) {
        return fmt.Errorf("certificate expired")
    }

    // Check certificate revocation list (CRL)
    if m.IsCertRevoked(cert) {
        return fmt.Errorf("certificate has been revoked")
    }

    // Verify certificate is whitelisted
    if !m.IsCertWhitelisted(cert) {
        return fmt.Errorf("certificate not in whitelist")
    }

    return nil
}

// Extract subject from certificate
func (m *AuthManager) ExtractSubjectFromCert(cert *x509.Certificate) (string, error) {
    if len(cert.Subject.CommonName) == 0 {
        return "", fmt.Errorf("certificate missing CN")
    }
    return cert.Subject.CommonName, nil
}
```

### Authorization

```go
// Role-based access control
type Role string

const (
    RoleAdmin  Role = "admin"
    RoleUser   Role = "user"
    RoleGuest  Role = "guest"
)

type AuthContext struct {
    Subject   string
    Cert      *x509.Certificate
    Roles     []Role
    IssuedAt  time.Time
    ExpiresAt time.Time
}

func (a *AuthContext) HasRole(role Role) bool {
    for _, r := range a.Roles {
        if r == role {
            return true
        }
    }
    return false
}

func (a *AuthContext) CanAdmin() bool {
    return a.HasRole(RoleAdmin)
}
```

## Input Validation

### Path Traversal Prevention

```go
func (e *LuaEngine) LoadScript(path string) (*Script, error) {
    // Clean and normalize path
    cleanPath := filepath.Clean(path)

    // Prevent absolute paths
    if filepath.IsAbs(cleanPath) {
        return nil, fmt.Errorf("absolute paths not allowed")
    }

    // Check for path traversal
    if strings.Contains(cleanPath, "..") {
        return nil, fmt.Errorf("path traversal not allowed")
    }

    // Resolve relative to base directory
    fullPath := filepath.Join(e.config.ScriptDir, cleanPath)

    // Verify resolved path is within allowed directory
    absPath, err := filepath.Abs(fullPath)
    if err != nil {
        return nil, err
    }
    absBase, err := filepath.Abs(e.config.ScriptDir)
    if err != nil {
        return nil, err
    }

    if !strings.HasPrefix(absPath, absBase) {
        return nil, fmt.Errorf("path outside allowed directory")
    }

    // Load script
    return e.loadScript(absPath)
}
```

### Input Sanitization

```go
func sanitizeLuaCode(code string) string {
    // Remove potentially dangerous patterns
    code = regexp.MustCompile(`\bos\.execute\s*\(`).ReplaceAllString(code, "")
    code = regexp.MustCompile(`\bio\.open\s*\(`).ReplaceAllString(code, "")

    return code
}
```

## Lua Sandboxing

### Module Restrictions

```go
type SandboxConfig struct {
    AllowedModules   []string  // Whitelist of Lua modules
    BlockedModules   []string  // Blacklist of Lua modules
    AllowedFunctions []string  // Whitelist of functions (module.function)
    BlockedFunctions []string  // Blacklist of functions
}

func (s *Sandbox) ApplyTo(L *lua.LState) error {
    // Remove blocked modules
    for _, module := range s.BlockedModules {
        L.SetGlobal(module, lua.LNil)
    }

    // Load only allowed modules
    for _, module := range s.AllowedModules {
        switch module {
        case "base":
            lua.OpenBase(L)
        case "string":
            lua.OpenString(L)
        case "table":
            lua.OpenTable(L)
        case "math":
            lua.OpenMath(L)
        case "system":
            s.loadSystemModule(L)
        case "network":
            s.loadNetworkModule(L)
        default:
            return fmt.Errorf("module not allowed: %s", module)
        }
    }

    return nil
}
```

### Function Restrictions

```go
func (s *Sandbox) RestrictDangerousFunctions(L *lua.LState) {
    // Block os.execute (potentially dangerous)
    L.SetGlobal("os", lua.LNil)

    // Create safe os module with limited functions
    osMod := L.NewTable()
    L.SetField(osMod, "getenv", L.NewFunction(safeGetEnv))
    L.SetField(osMod, "time", L.NewFunction(safeTime))
    L.SetField(osMod, "date", L.NewFunction(safeDate))
    L.SetGlobal("os", osMod)
}

func safeGetEnv(L *lua.LState) int {
    varName := L.CheckString(1)

    // Whitelist allowed environment variables
    allowedVars := map[string]bool{
        "PATH":          true,
        "HOME":          true,
        "LANG":          true,
    }

    if !allowedVars[varName] {
        L.Push(lua.LString(""))
        return 1
    }

    value := os.Getenv(varName)
    L.Push(lua.LString(value))
    return 1
}
```

### Resource Limits

```go
type ResourceLimits struct {
    MaxExecutionTime time.Duration
    MaxMemory      int64
    MaxOps         int
}

func (e *LuaEngine) ExecuteWithLimits(code string, limits *ResourceLimits) (*Result, error) {
    // Create context with timeout
    ctx, cancel := context.WithTimeout(context.Background(), limits.MaxExecutionTime)
    defer cancel()

    // Set context on Lua state
    e.L.SetContext(ctx)

    // Execute with memory monitoring
    startMem := getMemoryUsage()
    result, err := e.L.DoString(code)
    endMem := getMemoryUsage()

    // Check memory limit
    if endMem-startMem > limits.MaxMemory {
        return nil, fmt.Errorf("memory limit exceeded: %d bytes", endMem-startMem)
    }

    return result, err
}
```

## Network Security

### TLS Configuration

```go
func NewTLSConfig(cfg *TLSConfig) (*tls.Config, error) {
    // Load server certificate
    cert, err := tls.LoadX509KeyPair(cfg.CertFile, cfg.KeyFile)
    if err != nil {
        return nil, fmt.Errorf("failed to load certificate: %w", err)
    }

    // Load CA certificate
    caCert, err := os.ReadFile(cfg.CACertFile)
    if err != nil {
        return nil, fmt.Errorf("failed to load CA certificate: %w", err)
    }

    certPool := x509.NewCertPool()
    if !certPool.AppendCertsFromPEM(caCert) {
        return nil, fmt.Errorf("failed to parse CA certificate")
    }

    return &tls.Config{
        Certificates:       []tls.Certificate{cert},
        RootCAs:           certPool,
        ClientAuth:         tls.RequireAndVerifyClientCert,
        MinVersion:         tls.VersionTLS12,
        CipherSuites: []uint16{
            tls.TLS_ECDHE_RSA_WITH_AES_256_GCM_SHA384,
            tls.TLS_ECDHE_ECDSA_WITH_AES_256_GCM_SHA384,
            tls.TLS_ECDHE_RSA_WITH_CHACHA20_POLY1305,
            tls.TLS_ECDHE_ECDSA_WITH_CHACHA20_POLY1305,
        },
        CurvePreferences: []tls.CurveID{
            tls.CurveP256,
            tls.CurveP384,
            tls.CurveP521,
        },
        PreferServerCipherSuites: true,
    }, nil
}
```

### gRPC Interceptor

```go
func AuthInterceptor(authMgr *AuthManager) grpc.UnaryServerInterceptor {
    return func(ctx context.Context, req interface{}, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (interface{}, error) {
        // Extract peer info
        peer, ok := peer.FromContext(ctx)
        if !ok {
            return nil, status.Errorf(codes.Unauthenticated, "peer info not available")
        }

        // Extract TLS info
        tlsInfo, ok := peer.AuthInfo.(credentials.TLSInfo)
        if !ok || len(tlsInfo.State.PeerCertificates) == 0 {
            return nil, status.Errorf(codes.Unauthenticated, "no TLS certificate provided")
        }

        // Validate certificate
        cert := tlsInfo.State.PeerCertificates[0]
        if err := authMgr.ValidateClientCert(cert); err != nil {
            return nil, status.Errorf(codes.Unauthenticated, "certificate validation failed: %v", err)
        }

        // Create auth context
        subject, err := authMgr.ExtractSubjectFromCert(cert)
        if err != nil {
            return nil, status.Errorf(codes.Unauthenticated, "failed to extract subject: %v", err)
        }

        authCtx := &AuthContext{
            Subject:  subject,
            Cert:     cert,
            Roles:    authMgr.GetRolesForSubject(subject),
            IssuedAt: cert.NotBefore,
            ExpiresAt: cert.NotAfter,
        }

        // Inject auth context
        ctx = InjectAuthContext(ctx, authCtx)

        // Call handler
        return handler(ctx, req)
    }
}
```

## Logging and Auditing

### Security Logging

```go
func (s *SecurityLogger) LogSecurityEvent(ctx context.Context, event string, details map[string]interface{}) {
    // Extract auth context
    authCtx, _ := ExtractAuthContext(ctx)

    // Create log entry
    entry := map[string]interface{}{
        "timestamp":   time.Now().Unix(),
        "event":       event,
        "subject":     authCtx.Subject,
        "source_ip":   getSourceIP(ctx),
        "details":     details,
    }

    // Log security event
    s.logger.Warn("security event",
        zap.Any("entry", entry),
    )

    // Send to audit log
    s.auditLog.Write(entry)
}
```

### Audit Log

```go
type AuditEntry struct {
    Timestamp   int64
    Event       string
    Subject     string
    SourceIP    string
    Action      string
    Resource    string
    Success     bool
    Details     map[string]interface{}
}

type AuditLogger struct {
    file    *os.File
    encoder *json.Encoder
    mu      sync.Mutex
}

func (a *AuditLogger) Write(entry AuditEntry) error {
    a.mu.Lock()
    defer a.mu.Unlock()

    if err := a.encoder.Encode(entry); err != nil {
        return err
    }

    return a.file.Sync()
}
```

## Rate Limiting

### Token Bucket Rate Limiter

```go
type RateLimiter struct {
    clients map[string]*TokenBucket
    mu      sync.RWMutex
    rate    int           // requests per second
    burst   int           // maximum burst size
}

type TokenBucket struct {
    tokens    float64
    lastTime  time.Time
    mu        sync.Mutex
}

func (r *RateLimiter) Allow(subject string) bool {
    r.mu.RLock()
    bucket, ok := r.clients[subject]
    r.mu.RUnlock()

    if !ok {
        r.mu.Lock()
        bucket = &TokenBucket{
            tokens:   float64(r.burst),
            lastTime: time.Now(),
        }
        r.clients[subject] = bucket
        r.mu.Unlock()
    }

    bucket.mu.Lock()
    defer bucket.mu.Unlock()

    // Refill tokens
    now := time.Now()
    elapsed := now.Sub(bucket.lastTime).Seconds()
    bucket.tokens += elapsed * float64(r.rate)
    if bucket.tokens > float64(r.burst) {
        bucket.tokens = float64(r.burst)
    }

    // Consume token
    if bucket.tokens >= 1 {
        bucket.tokens--
        bucket.lastTime = now
        return true
    }

    return false
}
```

## Error Handling

### Don't Expose Internal State

```go
// Bad: exposes file system structure
func (e *LuaEngine) LoadScript(path string) error {
    if !fileExists(path) {
        return fmt.Errorf("file not found at %s", path)
    }
}

// Good: generic error message
func (e *LuaEngine) LoadScript(path string) error {
    if !fileExists(path) {
        return ErrScriptNotFound
    }
}
```

### Sensitive Data in Logs

```go
// Bad: logs password
logger.Info("user login",
    zap.String("username", username),
    zap.String("password", password),
)

// Good: logs only username
logger.Info("user login",
    zap.String("username", username),
    zap.Bool("success", true),
)
```

## Common Vulnerabilities

### SQL Injection

```go
// Bad: string concatenation
query := fmt.Sprintf("SELECT * FROM users WHERE name = '%s'", name)
db.Exec(query)

// Good: parameterized query
db.Query("SELECT * FROM users WHERE name = ?", name)
```

### Command Injection

```go
// Bad: string concatenation
cmd := fmt.Sprintf("ls %s", path)
exec.Command("sh", "-c", cmd)

// Good: use exec.Command with args
exec.Command("ls", path)
```

### Deserialization

```go
// Bad: untrusted deserialization
var data interface{}
json.Unmarshal(untrustedInput, &data)

// Good: validate input first
var safeInput SafeInput
if err := json.Unmarshal(untrustedInput, &safeInput); err != nil {
    return err
}
if !isValid(&safeInput) {
    return fmt.Errorf("invalid input")
}
```

## Security Testing

### Fuzz Testing

```go
func FuzzLuaEngine(f *testing.F) {
    engine := NewLuaEngine()

    f.Add([]byte("print('hello')"))
    f.Fuzz(func(t *testing.T, input []byte) {
        _, err := engine.Execute(string(input))
        if err != nil {
            t.Logf("Expected error for fuzzed input: %v", err)
        }
    })
}
```

### Security Scanning

```bash
# Run gosec security scanner
gosec ./...

# Run golangci-lint with security checks
golangci-lint run --enable=gosec ./...

# Static analysis
staticcheck ./...
```

## Compliance

### OWASP Top 10

1. **Injection**: Validate and sanitize all inputs
2. **Broken Authentication**: Use mTLS with certificate validation
3. **Sensitive Data Exposure**: Never log secrets, use encryption
4. **XML External Entities (XXE)**: Disable XML external entities
5. **Broken Access Control**: Implement role-based access control
6. **Security Misconfiguration**: Use secure defaults, validate config
7. **Cross-Site Scripting (XSS)**: N/A for gRPC, but validate outputs
8. **Insecure Deserialization**: Validate before deserialization
9. **Using Components with Known Vulnerabilities**: Regular dependency updates
10. **Insufficient Logging & Monitoring**: Log security events, implement audit

### GDPR Considerations

- Log data retention policies
- Right to erasure (delete scripts/data on request)
- Data export functionality
- Consent management

### SOC 2 Compliance

- Access controls and authentication
- Change management and logging
- Incident response procedures
- Risk assessment
- Continuous monitoring