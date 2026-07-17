package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"

	"shodow/moonbunny/pkg/config"
)

var fieldHelp = map[string]string{
	"Server name":                           "A human-readable name for this server instance (e.g. 'prod-api-1'). Used for identification in logs and monitoring.",
	"Environment":                           "Deployment environment. Common values: production, staging, development, testing.",
	"Version":                               "Application version string (e.g. '1.0.0'). Reported in health/status endpoints.",
	"Port":                                  "TCP port to listen on. Must be 1-65535 and not conflict with other services.",
	"Host":                                  "Network interface to bind to. Use '0.0.0.0' for all interfaces, '127.0.0.1' for local-only.",
	"Max receive message size (bytes, 0=unlimited)": "Maximum gRPC receive message size in bytes. 0 means unlimited. Increase for large Lua scripts.",
	"Max send message size (bytes, 0=unlimited)":    "Maximum gRPC send message size in bytes. 0 means unlimited. Increase for large execution results.",
	"Timeout (seconds)":                     "Request timeout in seconds. Applies to gRPC and Lua script execution.",
	"MCP endpoint path":                    "HTTP path for the MCP Streamable HTTP endpoint (default: /mcp). AI agents send JSON-RPC here.",
	"CORS origins (comma-separated)":       "Allowed CORS origins for the MCP HTTP endpoint. Use '*' for all origins, or comma-separated URLs.",
	"MCP mTLS enabled":                     "Enable mutual TLS for the MCP server (independent of gRPC mTLS). When enabled, MCP clients must present a valid certificate signed by the configured CA.",
	"MCP cert file":                        "Path to the MCP server TLS certificate file (PEM format).",
	"MCP key file":                         "Path to the MCP server TLS private key file (PEM format).",
	"MCP CA cert file":                     "Path to the Certificate Authority file used to verify MCP client certificates (PEM format).",
	"Script paths (comma-separated)":        "Directories or files to load Lua scripts from. Supports multiple paths separated by commas.",
	"Max memory (MB)":                       "Maximum memory per Lua VM in megabytes. Prevents runaway scripts from exhausting host memory.",
	"mTLS enabled":                          "Enable mutual TLS. When enabled, clients must present a valid certificate signed by the configured CA.",
	"Cert file":                             "Path to the server TLS certificate file (PEM format).",
	"Key file":                              "Path to the server TLS private key file (PEM format).",
	"CA cert file":                          "Path to the Certificate Authority file used to verify client certificates (PEM format).",
	"Client CA paths (comma-separated)":     "Additional CA certificate paths for client verification. Comma-separated list of PEM files.",
	"Workers":                               "Number of concurrent job processing workers. Set to CPU count for CPU-bound workloads.",
	"Queue size":                            "Maximum pending jobs in the queue. When full, new jobs are rejected until capacity frees up.",
	"Persist to disk":                       "Save job state to disk for recovery after restart. Recommended for production.",
	"Storage path":                          "Directory for persisting job state. Only used when 'Persist to disk' is enabled.",
	"Remote logging enabled":                "Send log entries to a remote UDP endpoint. Useful for centralized monitoring.",
	"Remote endpoint":                       "UDP endpoint for remote logging (e.g. 'udp://admin-host:5140'). Format: udp://host:port.",
	"Log level":                             "Minimum log level to output. Options: debug (verbose), info (default), warn (warnings only), error (errors only).",
	"Log format":                            "Log output format. 'json' for structured logs (recommended for production), 'text' for human-readable.",
}

func showHelp(label string) {
	if h, ok := fieldHelp[label]; ok {
		fmt.Printf("\n    Help: %s\n\n", h)
	} else {
		fmt.Printf("\n    No help available for this field.\n\n")
	}
}

func main() {
	flag.Usage = func() {
		out := flag.CommandLine.Output()
		_, _ = fmt.Fprintf(out, "Usage: xiaotu [command] [args]\n\n")
		_, _ = fmt.Fprintf(out, "Commands:\n")
		_, _ = fmt.Fprintf(out, "  configure        Interactive configuration setup\n")
		_, _ = fmt.Fprintf(out, "  set <key> <val>  Set a configuration value (dotted key, e.g. grpc.port)\n")
		_, _ = fmt.Fprintf(out, "  get <key>        Get a configuration value\n")
		_, _ = fmt.Fprintf(out, "  show             Show current configuration as JSON\n")
		_, _ = fmt.Fprintf(out, "  validate         Validate configuration\n")
		_, _ = fmt.Fprintf(out, "  pack <binary>    Pack configuration into a moonbunny binary\n")
		_, _ = fmt.Fprintf(out, "  unpack <binary>  Extract configuration from a moonbunny binary\n\n")
		_, _ = fmt.Fprintf(out, "The config file is %s (override with MOONBUNNY_CONFIG).\n\n", config.DefaultConfigPath)
		_, _ = fmt.Fprintf(out, "Examples:\n")
		_, _ = fmt.Fprintf(out, "  xiaotu set grpc.port 50051\n")
		_, _ = fmt.Fprintf(out, "  xiaotu set logging.remote_endpoint udp://localhost:5140\n")
		_, _ = fmt.Fprintf(out, "  xiaotu set logging.remote_enabled true\n")
		_, _ = fmt.Fprintf(out, "  xiaotu pack ./bin/moonbunny\n")
	}

	if len(os.Args) < 2 {
		flag.Usage()
		os.Exit(1)
	}

	switch os.Args[1] {
	case "configure":
		runConfigure()
	case "set":
		if len(os.Args) < 4 {
			fmt.Fprintln(os.Stderr, "Usage: xiaotu set <key> <value>   (e.g. xiaotu set grpc.port 50051)")
			os.Exit(1)
		}
		runSet(os.Args[2], os.Args[3])
	case "get":
		if len(os.Args) < 3 {
			fmt.Fprintln(os.Stderr, "Usage: xiaotu get <key>   (e.g. xiaotu get grpc.port)")
			os.Exit(1)
		}
		runGet(os.Args[2])
	case "show":
		runShow()
	case "validate":
		runValidate()
	case "pack":
		if len(os.Args) < 3 {
			fmt.Fprintln(os.Stderr, "Usage: xiaotu pack <binary-path>   (e.g. xiaotu pack ./bin/moonbunny)")
			os.Exit(1)
		}
		runPack(os.Args[2])
	case "unpack":
		if len(os.Args) < 3 {
			fmt.Fprintln(os.Stderr, "Usage: xiaotu unpack <binary-path>")
			os.Exit(1)
		}
		runUnpack(os.Args[2])
	case "-h", "--help", "help":
		flag.Usage()
	default:
		_, _ = fmt.Fprintf(os.Stderr, "Unknown command: %s\n\n", os.Args[1])
		flag.Usage()
		os.Exit(1)
	}
}

func fail(format string, a ...any) {
	_, _ = fmt.Fprintf(os.Stderr, format+"\n", a...)
	os.Exit(1)
}

// pathSuffix returns the MCP endpoint path for the summary line, defaulting to
// /mcp when unset.
func pathSuffix(path string) string {
	if path == "" {
		return "/mcp"
	}
	return path
}

func runConfigure() {
	cfg, err := config.LoadFile(config.ConfigPath())
	if err != nil {
		fail("load config: %v", err)
	}

	reader := bufio.NewReader(os.Stdin)

	fmt.Println("Moonbunny Configuration Wizard")
	fmt.Println("Press Enter to keep the current/default value.")
	fmt.Println("Type ? for help on any field.")
	fmt.Println()

	// --- Server ---
	fmt.Println("--- Server ---")
	if cfg.Server == nil {
		cfg.Server = &config.ServerConfig{}
	}
	cfg.Server.Name = promptString(reader, "Server name", cfg.Server.Name)
	cfg.Server.Environment = promptString(reader, "Environment (e.g. production, development)", cfg.Server.Environment)
	cfg.Server.Version = promptString(reader, "Version", cfg.Server.Version)
	fmt.Println()

	// --- gRPC ---
	fmt.Println("--- gRPC ---")
	if cfg.GRPC == nil {
		cfg.GRPC = &config.GRPCConfig{}
	}
	cfg.GRPC.Port = promptInt(reader, "Port", cfg.GRPC.Port)
	cfg.GRPC.Host = promptString(reader, "Host", cfg.GRPC.Host)
	cfg.GRPC.MaxRecvMsgSize = promptInt(reader, "Max receive message size (bytes, 0=unlimited)", cfg.GRPC.MaxRecvMsgSize)
	cfg.GRPC.MaxSendMsgSize = promptInt(reader, "Max send message size (bytes, 0=unlimited)", cfg.GRPC.MaxSendMsgSize)
	cfg.GRPC.Timeout = promptInt(reader, "Timeout (seconds)", cfg.GRPC.Timeout)
	fmt.Println()

	// --- MCP ---
	fmt.Println("--- MCP ---")
	if cfg.MCP == nil {
		cfg.MCP = &config.MCPConfig{}
	}
	cfg.MCP.Port = promptInt(reader, "Port", cfg.MCP.Port)
	cfg.MCP.Host = promptString(reader, "Host", cfg.MCP.Host)
	cfg.MCP.Path = promptString(reader, "MCP endpoint path", cfg.MCP.Path)
	cfg.MCP.CORS = promptStringSlice(reader, "CORS origins (comma-separated)", cfg.MCP.CORS)
	fmt.Println()

	// --- MCP mTLS ---
	fmt.Println("--- MCP mTLS ---")
	cfg.MCP.MTLS.Enabled = promptBool(reader, "MCP mTLS enabled", cfg.MCP.MTLS.Enabled)
	cfg.MCP.MTLS.CertFile = promptString(reader, "MCP cert file", cfg.MCP.MTLS.CertFile)
	cfg.MCP.MTLS.KeyFile = promptString(reader, "MCP key file", cfg.MCP.MTLS.KeyFile)
	cfg.MCP.MTLS.CACertFile = promptString(reader, "MCP CA cert file", cfg.MCP.MTLS.CACertFile)
	fmt.Println()

	// --- Lua ---
	fmt.Println("--- Lua ---")
	if cfg.Lua == nil {
		cfg.Lua = &config.LuaConfig{}
	}
	cfg.Lua.ScriptPaths = promptStringSlice(reader, "Script paths (comma-separated)", cfg.Lua.ScriptPaths)
	cfg.Lua.MaxMemory = promptInt64(reader, "Max memory (MB)", cfg.Lua.MaxMemory)
	cfg.Lua.Timeout = promptInt(reader, "Timeout (seconds)", cfg.Lua.Timeout)
	fmt.Println()

	// --- Auth ---
	fmt.Println("--- Auth ---")
	if cfg.Auth == nil {
		cfg.Auth = &config.AuthConfig{}
	}
	cfg.Auth.MTLS.Enabled = promptBool(reader, "mTLS enabled", cfg.Auth.MTLS.Enabled)
	cfg.Auth.MTLS.CertFile = promptString(reader, "Cert file", cfg.Auth.MTLS.CertFile)
	cfg.Auth.MTLS.KeyFile = promptString(reader, "Key file", cfg.Auth.MTLS.KeyFile)
	cfg.Auth.MTLS.CACertFile = promptString(reader, "CA cert file", cfg.Auth.MTLS.CACertFile)
	cfg.Auth.MTLS.ClientCAs = promptStringSlice(reader, "Client CA paths (comma-separated)", cfg.Auth.MTLS.ClientCAs)
	fmt.Println()

	// --- Jobs ---
	fmt.Println("--- Jobs ---")
	if cfg.Jobs == nil {
		cfg.Jobs = &config.JobsConfig{}
	}
	cfg.Jobs.Workers = promptInt(reader, "Workers", cfg.Jobs.Workers)
	cfg.Jobs.QueueSize = promptInt(reader, "Queue size", cfg.Jobs.QueueSize)
	cfg.Jobs.PersistToDisk = promptBool(reader, "Persist to disk", cfg.Jobs.PersistToDisk)
	cfg.Jobs.StoragePath = promptString(reader, "Storage path", cfg.Jobs.StoragePath)
	fmt.Println()

	// --- Logging ---
	fmt.Println("--- Logging ---")
	if cfg.Logging == nil {
		cfg.Logging = &config.LoggingConfig{}
	}
	cfg.Logging.RemoteEnabled = promptBool(reader, "Remote logging enabled", cfg.Logging.RemoteEnabled)
	cfg.Logging.RemoteEndpoint = promptString(reader, "Remote endpoint (e.g. udp://host:5140)", cfg.Logging.RemoteEndpoint)
	cfg.Logging.Level = promptString(reader, "Log level (debug, info, warn, error)", cfg.Logging.Level)
	cfg.Logging.Format = promptString(reader, "Log format (json, text)", cfg.Logging.Format)
	fmt.Println()

	// Save
	if err := config.SaveFile(config.ConfigPath(), cfg); err != nil {
		fail("save config: %v", err)
	}
	fmt.Printf("Configuration saved to %s\n", config.ConfigPath())

	// Summary
	fmt.Println()
	fmt.Println("--- Summary ---")
	if cfg.Server != nil && cfg.Server.Name != "" {
		fmt.Printf("  Server:     %s (%s)\n", cfg.Server.Name, cfg.Server.Environment)
	}
	if cfg.GRPC != nil {
		fmt.Printf("  gRPC:       %s:%d\n", cfg.GRPC.Host, cfg.GRPC.Port)
	}
	if cfg.MCP != nil {
		fmt.Printf("  MCP:        %s:%d%s\n", cfg.MCP.Host, cfg.MCP.Port, pathSuffix(cfg.MCP.Path))
		if cfg.MCP.MTLS.Enabled {
			fmt.Println("  MCP mTLS:   enabled")
		}
	}
	if cfg.Lua != nil && cfg.Lua.MaxMemory > 0 {
		fmt.Printf("  Lua:        %d MB, %ds timeout\n", cfg.Lua.MaxMemory, cfg.Lua.Timeout)
	}
	if cfg.Auth != nil && cfg.Auth.MTLS.Enabled {
		fmt.Println("  mTLS:       enabled")
	}
	if cfg.Logging != nil {
		fmt.Printf("  Logging:    level=%s remote=%v\n", cfg.Logging.Level, cfg.Logging.RemoteEnabled)
	}
}

func promptString(reader *bufio.Reader, label, current string) string {
	for {
		if current != "" {
			fmt.Printf("  %s [%s]: ", label, current)
		} else {
			fmt.Printf("  %s: ", label)
		}
		line, _ := reader.ReadString('\n')
		line = strings.TrimRight(line, "\r\n")
		line = strings.TrimSpace(line)
		if line == "?" {
			showHelp(label)
			continue
		}
		if line == "" {
			return current
		}
		return line
	}
}

func promptInt(reader *bufio.Reader, label string, current int) int {
	for {
		if current != 0 {
			fmt.Printf("  %s [%d]: ", label, current)
		} else {
			fmt.Printf("  %s: ", label)
		}
		line, _ := reader.ReadString('\n')
		line = strings.TrimRight(line, "\r\n")
		line = strings.TrimSpace(line)
		if line == "?" {
			showHelp(label)
			continue
		}
		if line == "" {
			return current
		}
		n, err := strconv.Atoi(line)
		if err != nil {
			fmt.Fprintf(os.Stderr, "  Invalid number, keeping default (%d)\n", current)
			return current
		}
		return n
	}
}

func promptInt64(reader *bufio.Reader, label string, current int64) int64 {
	for {
		if current != 0 {
			fmt.Printf("  %s [%d]: ", label, current)
		} else {
			fmt.Printf("  %s: ", label)
		}
		line, _ := reader.ReadString('\n')
		line = strings.TrimRight(line, "\r\n")
		line = strings.TrimSpace(line)
		if line == "?" {
			showHelp(label)
			continue
		}
		if line == "" {
			return current
		}
		n, err := strconv.ParseInt(line, 10, 64)
		if err != nil {
			fmt.Fprintf(os.Stderr, "  Invalid number, keeping default (%d)\n", current)
			return current
		}
		return n
	}
}

func promptBool(reader *bufio.Reader, label string, current bool) bool {
	for {
		hint := "y/N"
		if current {
			hint = "Y/n"
		}
		fmt.Printf("  %s [%s]: ", label, hint)
		line, _ := reader.ReadString('\n')
		line = strings.TrimRight(line, "\r\n")
		line = strings.TrimSpace(line)
		if line == "?" {
			showHelp(label)
			continue
		}
		if line == "" {
			return current
		}
		switch strings.ToLower(line) {
		case "y", "yes", "true", "1":
			return true
		case "n", "no", "false", "0":
			return false
		default:
			_, _ = fmt.Fprintf(os.Stderr, "  Invalid boolean, keeping default (%v)\n", current)
			return current
		}
	}
}

func promptStringSlice(reader *bufio.Reader, label string, current []string) []string {
	for {
		defaultStr := strings.Join(current, ", ")
		if defaultStr != "" {
			fmt.Printf("  %s [%s]: ", label, defaultStr)
		} else {
			fmt.Printf("  %s: ", label)
		}
		line, _ := reader.ReadString('\n')
		line = strings.TrimRight(line, "\r\n")
		line = strings.TrimSpace(line)
		if line == "?" {
			showHelp(label)
			continue
		}
		if line == "" {
			return current
		}
		parts := strings.Split(line, ",")
		out := make([]string, 0, len(parts))
		for _, p := range parts {
			if t := strings.TrimSpace(p); t != "" {
				out = append(out, t)
			}
		}
		return out
	}
}

func runSet(key, value string) {
	cfg, err := config.LoadFile(config.ConfigPath())
	if err != nil {
		fail("load config: %v", err)
	}
	if err := config.SetKey(cfg, key, value); err != nil {
		fail("%v", err)
	}
	if err := config.SaveFile(config.ConfigPath(), cfg); err != nil {
		fail("save config: %v", err)
	}
	fmt.Printf("Set %s = %s\n", key, value)
}

func runGet(key string) {
	cfg, err := config.LoadFile(config.ConfigPath())
	if err != nil {
		fail("load config: %v", err)
	}
	v, err := config.GetKey(cfg, key)
	if err != nil {
		fail("%v", err)
	}
	fmt.Println(v)
}

func runShow() {
	cfg, err := config.LoadFile(config.ConfigPath())
	if err != nil {
		fail("load config: %v", err)
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		fail("marshal config: %v", err)
	}
	fmt.Println(string(data))
}

func runValidate() {
	cfg, err := config.LoadFile(config.ConfigPath())
	if err != nil {
		fail("load config: %v", err)
	}
	if err := config.Validate(cfg); err != nil {
		fail("invalid configuration: %v", err)
	}
	fmt.Println("configuration is valid")
}

func runPack(binaryPath string) {
	cfg, err := config.LoadFile(config.ConfigPath())
	if err != nil {
		fail("load config: %v", err)
	}
	if err := config.WriteEmbeddedConfig(binaryPath, cfg); err != nil {
		fail("pack config: %v", err)
	}
	fmt.Printf("Configuration packed into %s\n", binaryPath)
}

func runUnpack(binaryPath string) {
	cfg, err := config.ReadEmbeddedConfig(binaryPath)
	if err != nil {
		fail("unpack config: %v", err)
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		fail("marshal config: %v", err)
	}
	fmt.Println(string(data))
}
