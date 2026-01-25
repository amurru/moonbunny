package main

import (
	"flag"
	"fmt"
	"os"

	"shodow/moonbunny/pkg/config"
)

func main() {
	flag.Usage = func() {
		fmt.Fprintf(flag.CommandLine.Output(), "Usage: xiaotu [command] [args]\n\n")
		fmt.Fprintf(flag.CommandLine.Output(), "Commands:\n")
		fmt.Fprintf(flag.CommandLine.Output(), "  configure        Interactive configuration setup\n")
		fmt.Fprintf(flag.CommandLine.Output(), "  set <key> <value>  Set configuration value\n")
		fmt.Fprintf(flag.CommandLine.Output(), "  get <key>         Get configuration value\n")
		fmt.Fprintf(flag.CommandLine.Output(), "  show               Show current configuration\n")
		fmt.Fprintf(flag.CommandLine.Output(), "  validate           Validate configuration\n")
		fmt.Fprintf(flag.CommandLine.Output(), "  pack <binary>      Pack configuration into binary\n")
		fmt.Fprintf(flag.CommandLine.Output(), "  unpack <binary>    Extract configuration from binary\n\n")
		fmt.Fprintf(flag.CommandLine.Output(), "Examples:\n")
		fmt.Fprintf(flag.CommandLine.Output(), "  xiaotu set grpc.port 50051\n")
		fmt.Fprintf(flag.CommandLine.Output(), "  xiaotu set logging.remote_endpoint udp://localhost:5140\n")
		fmt.Fprintf(flag.CommandLine.Output(), "  xiaotu pack ./bin/moonbunny\n")
		fmt.Fprintf(flag.CommandLine.Output(), "  xiaotu show\n")
	}

	if len(os.Args) < 2 {
		flag.Usage()
		os.Exit(1)
	}

	command := os.Args[1]

	switch command {
	case "configure":
		runConfigure()
	case "set":
		if len(os.Args) < 4 {
			fmt.Fprintf(os.Stderr, "Usage: xiaotu set <key> <value>\n")
			fmt.Fprintf(os.Stderr, "Example: xiaotu set grpc.port 50051\n")
			os.Exit(1)
		}
		runSet(os.Args[2], os.Args[3])
	case "get":
		if len(os.Args) < 3 {
			fmt.Fprintf(os.Stderr, "Usage: xiaotu get <key>\n")
			fmt.Fprintf(os.Stderr, "Example: xiaotu get grpc.port\n")
			os.Exit(1)
		}
		runGet(os.Args[2])
	case "show":
		runShow()
	case "validate":
		runValidate()
	case "pack":
		if len(os.Args) < 3 {
			fmt.Fprintf(os.Stderr, "Usage: xiaotu pack <binary-path>\n")
			fmt.Fprintf(os.Stderr, "Example: xiaotu pack ./bin/moonbunny\n")
			os.Exit(1)
		}
		runPack(os.Args[2])
	case "unpack":
		if len(os.Args) < 3 {
			fmt.Fprintf(os.Stderr, "Usage: xiaotu unpack <binary-path>\n")
			fmt.Fprintf(os.Stderr, "Example: xiaotu unpack ./bin/moonbunny\n")
			os.Exit(1)
		}
		runUnpack(os.Args[2])
	default:
		fmt.Fprintf(os.Stderr, "Unknown command: %s\n\n", command)
		flag.Usage()
		os.Exit(1)
	}
}

func runConfigure() {
	fmt.Println("Interactive configuration setup")
	fmt.Println("This is a placeholder - to be implemented with full interactive prompts")
	fmt.Println("\nFor now, use 'xiaotu set' to set individual values:")
	fmt.Println("  xiaotu set grpc.port 50051")
	fmt.Println("  xiaotu set logging.remote_endpoint udp://admin.example.com:5140")
}

func runSet(key, value string) {
	fmt.Printf("Setting %s = %s\n", key, value)
	fmt.Println("This is a placeholder - to be implemented")
}

func runGet(key string) {
	fmt.Printf("Getting %s\n", key)
	fmt.Println("This is a placeholder - to be implemented")
}

func runShow() {
	fmt.Println("Current configuration:")
	fmt.Println("This is a placeholder - to be implemented")
}

func runValidate() {
	fmt.Println("Validating configuration...")
	fmt.Println("This is a placeholder - to be implemented")
}

func runPack(binaryPath string) {
	cfg := config.DefaultConfig()

	if err := config.WriteEmbeddedConfig(binaryPath, cfg); err != nil {
		fmt.Fprintf(os.Stderr, "Failed to pack config: %v\n", err)
		os.Exit(1)
	}

	fmt.Printf("Configuration packed into %s\n", binaryPath)
}

func runUnpack(binaryPath string) {
	cfg, err := config.ReadEmbeddedConfig(binaryPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to unpack config: %v\n", err)
		os.Exit(1)
	}

	fmt.Println("Configuration extracted from binary:")
	if cfg.Server != nil {
		fmt.Printf("  Server name: %s\n", cfg.Server.Name)
		fmt.Printf("  Environment: %s\n", cfg.Server.Environment)
		fmt.Printf("  Version: %s\n", cfg.Server.Version)
	}
	if cfg.GRPC != nil {
		fmt.Printf("  gRPC port: %d\n", cfg.GRPC.Port)
		fmt.Printf("  gRPC host: %s\n", cfg.GRPC.Host)
	}
	if cfg.MCP != nil {
		fmt.Printf("  MCP port: %d\n", cfg.MCP.Port)
		fmt.Printf("  MCP host: %s\n", cfg.MCP.Host)
	}
	if cfg.Lua != nil {
		fmt.Printf("  Lua max memory: %d MB\n", cfg.Lua.MaxMemory)
		fmt.Printf("  Lua timeout: %d seconds\n", cfg.Lua.Timeout)
	}
	if cfg.Logging != nil {
		fmt.Printf("  Remote logging: %v\n", cfg.Logging.RemoteEnabled)
		if cfg.Logging.RemoteEndpoint != "" {
			fmt.Printf("  Remote endpoint: %s\n", cfg.Logging.RemoteEndpoint)
		}
	}
}
