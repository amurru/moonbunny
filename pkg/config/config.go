package config

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"os"
)

const (
	MBXCStartMarker = "MBXC_START"
	MBXCEndMarker   = "MBXC_END"
)

type Config struct {
	Server  *ServerConfig  `json:"server,omitempty"`
	GRPC    *GRPCConfig    `json:"grpc,omitempty"`
	MCP     *MCPConfig     `json:"mcp,omitempty"`
	Lua     *LuaConfig     `json:"lua,omitempty"`
	Auth    *AuthConfig    `json:"auth,omitempty"`
	Jobs    *JobsConfig    `json:"jobs,omitempty"`
	Logging *LoggingConfig `json:"logging,omitempty"`
	Policy  *PolicyConfig  `json:"policy,omitempty"`
}

type ServerConfig struct {
	Name        string `json:"name,omitempty"`
	Environment string `json:"environment,omitempty"`
	Version     string `json:"version,omitempty"`
}

type GRPCConfig struct {
	Port           int    `json:"port,omitempty"`
	Host           string `json:"host,omitempty"`
	MaxRecvMsgSize int    `json:"max_recv_msg_size,omitempty"`
	MaxSendMsgSize int    `json:"max_send_msg_size,omitempty"`
	Timeout        int    `json:"timeout_seconds,omitempty"`
}

type MCPConfig struct {
	Port int    `json:"port,omitempty"`
	Host string `json:"host,omitempty"`
	// Path is the Streamable HTTP endpoint path (default "/mcp"). It replaces
	// the deprecated sse_path: the MCP server no longer serves the old
	// two-endpoint HTTP+SSE transport.
	Path string   `json:"path,omitempty"`
	CORS []string `json:"cors_origins,omitempty"`
	// MTLS configures optional mutual TLS for the MCP Streamable HTTP server.
	// It is intentionally separate from auth.mtls (which governs gRPC) so each
	// transport can be secured independently.
	MTLS MCPMTLS `json:"mtls,omitempty"`
}

// MCPMTLS holds the certificate material for the MCP server's optional mTLS
// transport. When Enabled is true the server requires and verifies a client
// certificate signed by CACertFile.
type MCPMTLS struct {
	Enabled    bool   `json:"enabled,omitempty"`
	CertFile   string `json:"cert_file,omitempty"`
	KeyFile    string `json:"key_file,omitempty"`
	CACertFile string `json:"ca_cert_file,omitempty"`
}

type LuaConfig struct {
	ScriptPaths []string `json:"script_paths,omitempty"`
	MaxMemory   int64    `json:"max_memory_mb,omitempty"`
	Timeout     int      `json:"timeout_seconds,omitempty"`
}

type AuthConfig struct {
	MTLS struct {
		Enabled    bool     `json:"enabled,omitempty"`
		CertFile   string   `json:"cert_file,omitempty"`
		KeyFile    string   `json:"key_file,omitempty"`
		CACertFile string   `json:"ca_cert_file,omitempty"`
		ClientCAs  []string `json:"client_ca_paths,omitempty"`
	} `json:"mtls,omitempty"`
}

type JobsConfig struct {
	Workers       int    `json:"workers,omitempty"`
	QueueSize     int    `json:"queue_size,omitempty"`
	PersistToDisk bool   `json:"persist_to_disk,omitempty"`
	StoragePath   string `json:"storage_path,omitempty"`
}

type LoggingConfig struct {
	RemoteEnabled  bool   `json:"remote_enabled,omitempty"`
	RemoteEndpoint string `json:"remote_endpoint,omitempty"`
	Level          string `json:"level,omitempty"`
	Format         string `json:"format,omitempty"`
}

// PolicyConfig holds build-time base security policies loaded read-only from
// MBXC at startup. Runtime SetPolicy/DeletePolicy changes are an in-memory
// overlay in the server and are not written back here.
type PolicyConfig struct {
	Policies []PolicyDef `json:"policies,omitempty"`
}

// PolicyDef mirrors the proto SecurityPolicy fields relevant at config time.
type PolicyDef struct {
	Name                  string            `json:"name"`
	Description           string            `json:"description,omitempty"`
	Active                bool              `json:"active,omitempty"`
	MaxExecutionTime      string            `json:"max_execution_time,omitempty"` // Go duration string, e.g. "30s"
	MaxMemoryMB           int64             `json:"max_memory_mb,omitempty"`
	AllowedModules        []string          `json:"allowed_modules,omitempty"`
	BlockedModules        []string          `json:"blocked_modules,omitempty"`
	MaxFileOperations     int32             `json:"max_file_operations,omitempty"`
	MaxNetworkConnections int32             `json:"max_network_connections,omitempty"`
	AllowNetworkAccess    bool              `json:"allow_network_access,omitempty"`
	AllowDebug            bool              `json:"allow_debug,omitempty"`
	AllowPackageLoading   bool              `json:"allow_package_loading,omitempty"`
	AllowRequire          bool              `json:"allow_require,omitempty"`
	EnableSandbox         bool              `json:"enable_sandbox,omitempty"`
	RestrictFilesystem    bool              `json:"restrict_filesystem,omitempty"`
	RestrictNetwork       bool              `json:"restrict_network,omitempty"`
	CustomRules           map[string]string `json:"custom_rules,omitempty"`
}

func DefaultConfig() *Config {
	return &Config{
		GRPC: &GRPCConfig{
			Port: 50051,
			Host: "0.0.0.0",
		},
		MCP: &MCPConfig{
			Port: 50052,
			Host: "0.0.0.0",
			Path: "/mcp",
		},
	}
}

func PackMBXC(cfg *Config) ([]byte, error) {
	data, err := json.Marshal(cfg)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal config: %w", err)
	}

	checksum := crc32.ChecksumIEEE(data)

	buf := new(bytes.Buffer)
	buf.WriteString(MBXCStartMarker)

	version := []byte{0x00, 0x01}
	buf.Write(version)

	length := make([]byte, 4)
	binary.BigEndian.PutUint32(length, uint32(len(data)))
	buf.Write(length)

	buf.Write(data)

	crc := make([]byte, 4)
	binary.BigEndian.PutUint32(crc, checksum)
	buf.Write(crc)

	buf.WriteString(MBXCEndMarker)

	return buf.Bytes(), nil
}

func UnpackMBXC(data []byte) (*Config, error) {
	startIdx := bytes.Index(data, []byte(MBXCStartMarker))
	if startIdx == -1 {
		return nil, fmt.Errorf("start marker not found")
	}

	endIdx := bytes.Index(data, []byte(MBXCEndMarker))
	if endIdx == -1 {
		return nil, fmt.Errorf("end marker not found")
	}

	if endIdx <= startIdx {
		return nil, fmt.Errorf("invalid marker positions")
	}

	header := data[startIdx+len(MBXCStartMarker) : endIdx]
	if len(header) < 10 {
		return nil, fmt.Errorf("header too short")
	}

	version := binary.BigEndian.Uint16(header[0:2])
	if version != 1 {
		return nil, fmt.Errorf("unsupported version: %d (expected 1)", version)
	}

	configLen := binary.BigEndian.Uint32(header[2:6])
	if int(configLen) > len(header)-10 {
		return nil, fmt.Errorf("invalid config length: %d", configLen)
	}

	configData := header[6 : 6+configLen]
	checksum := binary.BigEndian.Uint32(header[6+configLen : 6+configLen+4])

	computed := crc32.ChecksumIEEE(configData)
	if checksum != computed {
		return nil, fmt.Errorf("CRC32 checksum mismatch: expected %d, got %d", computed, checksum)
	}

	var cfg Config
	if err := json.Unmarshal(configData, &cfg); err != nil {
		return nil, fmt.Errorf("failed to unmarshal config: %w", err)
	}

	return &cfg, nil
}

func ReadEmbeddedConfig(binaryPath string) (*Config, error) {
	file, err := os.Open(binaryPath)
	if err != nil {
		return nil, fmt.Errorf("failed to open binary: %w", err)
	}
	defer func() { _ = file.Close() }()

	info, err := file.Stat()
	if err != nil {
		return nil, fmt.Errorf("failed to stat binary: %w", err)
	}

	fileSize := info.Size()
	if fileSize < 1024 {
		return nil, fmt.Errorf("binary too small for embedded config")
	}

	readSize := int64(1024)
	if fileSize < readSize {
		readSize = fileSize
	}

	buf := make([]byte, readSize)
	_, err = file.ReadAt(buf, fileSize-readSize)
	if err != nil {
		return nil, fmt.Errorf("failed to read config: %w", err)
	}

	return UnpackMBXC(buf)
}

func WriteEmbeddedConfig(binaryPath string, cfg *Config) error {
	packed, err := PackMBXC(cfg)
	if err != nil {
		return err
	}

	file, err := os.OpenFile(binaryPath, os.O_APPEND|os.O_WRONLY, 0644)
	if err != nil {
		return fmt.Errorf("failed to open binary for writing: %w", err)
	}
	defer func() { _ = file.Close() }()

	_, err = file.Write(packed)
	if err != nil {
		return fmt.Errorf("failed to write packed config: %w", err)
	}

	return nil
}

func Validate(cfg *Config) error {
	if cfg.GRPC != nil && (cfg.GRPC.Port < 1 || cfg.GRPC.Port > 65535) {
		return fmt.Errorf("invalid gRPC port: %d", cfg.GRPC.Port)
	}

	if cfg.MCP != nil && (cfg.MCP.Port < 1 || cfg.MCP.Port > 65535) {
		return fmt.Errorf("invalid MCP port: %d", cfg.MCP.Port)
	}

	if cfg.MCP != nil && cfg.MCP.MTLS.Enabled {
		m := cfg.MCP.MTLS
		for _, f := range []struct{ name, path string }{
			{"cert_file", m.CertFile},
			{"key_file", m.KeyFile},
			{"ca_cert_file", m.CACertFile},
		} {
			if f.path == "" {
				return fmt.Errorf("mcp.mtls.%s is required when mcp.mtls.enabled is true", f.name)
			}
			if _, err := os.Stat(f.path); err != nil {
				return fmt.Errorf("mcp.mtls.%s %q: %v", f.name, f.path, err)
			}
		}
	}

	if cfg.GRPC != nil && cfg.GRPC.MaxRecvMsgSize < 0 {
		return fmt.Errorf("invalid max_recv_msg_size: %d", cfg.GRPC.MaxRecvMsgSize)
	}

	if cfg.GRPC != nil && cfg.GRPC.MaxSendMsgSize < 0 {
		return fmt.Errorf("invalid max_send_msg_size: %d", cfg.GRPC.MaxSendMsgSize)
	}

	if cfg.Lua != nil && cfg.Lua.MaxMemory < 0 {
		return fmt.Errorf("invalid max_memory_mb: %d", cfg.Lua.MaxMemory)
	}

	if cfg.Lua != nil && cfg.Lua.Timeout < 0 {
		return fmt.Errorf("invalid timeout_seconds: %d", cfg.Lua.Timeout)
	}

	if cfg.Logging != nil && cfg.Logging.RemoteEnabled {
		if cfg.Logging.RemoteEndpoint == "" {
			return fmt.Errorf("remote logging enabled but no endpoint specified")
		}
	}

	return nil
}
