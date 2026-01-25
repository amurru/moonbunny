package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"

	"shodow/moonbunny/pkg/config"
)

var (
	genCert = flag.Bool("gen-cert", false, "Generate SSL certificates")
	version = flag.Bool("version", false, "Show version information")
)

const (
	binaryVersion         = "0.1.0"
	serviceName           = "moonbunny"
	exitCodeNoConfig      = 1
	exitCodeInvalidConfig = 2
	exitCodeCorruptConfig = 3
)

func main() {
	flag.Parse()

	if *version {
		fmt.Printf("%s version %s\n", serviceName, binaryVersion)
		os.Exit(0)
	}

	if *genCert {
		if err := generateCertificates(); err != nil {
			log.Fatalf("Failed to generate certificates: %v", err)
		}
		os.Exit(0)
	}

	binaryPath, err := os.Executable()
	if err != nil {
		log.Fatalf("Failed to get binary path: %v", err)
	}

	cfg, err := config.ReadEmbeddedConfig(binaryPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "ERROR: Failed to read embedded configuration: %v\n\n", err)
		fmt.Fprintf(os.Stderr, "To fix:\n")
		fmt.Fprintf(os.Stderr, "  1. Run: xiaotu configure\n")
		fmt.Fprintf(os.Stderr, "  2. Run: xiaotu pack %s\n\n", binaryPath)
		os.Exit(exitCodeNoConfig)
	}

	if err := config.Validate(cfg); err != nil {
		fmt.Fprintf(os.Stderr, "ERROR: Invalid configuration: %v\n\n", err)
		fmt.Fprintf(os.Stderr, "To fix:\n")
		fmt.Fprintf(os.Stderr, "  1. Run: xiaotu configure\n")
		fmt.Fprintf(os.Stderr, "  2. Run: xiaotu validate\n")
		fmt.Fprintf(os.Stderr, "  3. Run: xiaotu pack %s\n\n", binaryPath)
		os.Exit(exitCodeInvalidConfig)
	}

	log.Printf("Starting moonbunny version %s", binaryVersion)

	startServers(cfg)
}

func startServers(cfg *config.Config) {
	fmt.Println("Servers to be implemented in pkg/grpc and pkg/mcp")
	fmt.Printf("gRPC server: port=%d, host=%s\n", cfg.GRPC.Port, cfg.GRPC.Host)
	fmt.Printf("MCP server: port=%d, host=%s\n", cfg.MCP.Port, cfg.MCP.Host)

	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)

	<-sigChan
	log.Println("Shutting down gracefully")
}

func generateCertificates() error {
	fmt.Println("Generating SSL certificates...")
	fmt.Println("This is a placeholder - to be implemented")
	return nil
}
