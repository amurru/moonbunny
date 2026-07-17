package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"

	"shodow/moonbunny/pkg/certs"
	"shodow/moonbunny/pkg/config"
	grpcserver "shodow/moonbunny/pkg/grpc"
	"shodow/moonbunny/pkg/mcp"
	"shodow/moonbunny/pkg/remote"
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

	if err := startServers(cfg); err != nil {
		log.Fatalf("Failed to start servers: %v", err)
	}
}

// startServers brings up the remote logger (if configured), the gRPC server,
// and the MCP server, then blocks until a termination signal is received.
func startServers(cfg *config.Config) error {
	// Remote UDP logger (optional). Fire-and-forget; failure is non-fatal.
	loggingEnabled := cfg.Logging != nil && cfg.Logging.RemoteEnabled
	var endpoint string
	if cfg.Logging != nil {
		endpoint = cfg.Logging.RemoteEndpoint
	}
	logger, err := remote.NewRemoteLoggerFromConfig(loggingEnabled, endpoint)
	if err != nil {
		log.Printf("Remote logger disabled: %v", err)
	} else if logger != nil {
		logger.Start()
		defer logger.Stop()
		logger.Info("moonbunny starting", nil)
	}

	grpcSrv, err := grpcserver.NewServer(cfg)
	if err != nil {
		return fmt.Errorf("create grpc server: %w", err)
	}
	grpcSrv.SetLogger(logger)
	if err := grpcSrv.Start(); err != nil {
		return fmt.Errorf("start grpc server: %w", err)
	}
	defer func() {
		if err := grpcSrv.Stop(); err != nil {
			log.Printf("Error stopping gRPC server: %v", err)
		}
	}()

	mcpSrv, err := mcp.NewServer(cfg, grpcSrv)
	if err != nil {
		return fmt.Errorf("create mcp server: %w", err)
	}
	if err := mcpSrv.Start(); err != nil {
		return fmt.Errorf("start mcp server: %w", err)
	}
	defer func() {
		if err := mcpSrv.Stop(); err != nil {
			log.Printf("Error stopping MCP server: %v", err)
		}
	}()

	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)
	sig := <-sigChan
	log.Printf("Received signal %s, shutting down gracefully", sig)

	return nil
}

func generateCertificates() error {
	const dir = "certs"
	fmt.Printf("Generating mTLS certificates in %s/...\n", dir)
	if err := certs.Generate(dir); err != nil {
		return err
	}
	fmt.Printf("Created %s/%s, %s/%s, %s/%s\n",
		dir, certs.CAFile, dir, certs.CertFile, dir, certs.KeyFile)
	fmt.Println("\nThe server certificate is valid for localhost/127.0.0.1 (regenerate")
	fmt.Println("with production SANs for real deployments). To enable mTLS on gRPC:")
	fmt.Printf("  xiaotu set auth.mtls.enabled true\n")
	fmt.Printf("  xiaotu set auth.mtls.cert_file %s/%s\n", dir, certs.CertFile)
	fmt.Printf("  xiaotu set auth.mtls.key_file %s/%s\n", dir, certs.KeyFile)
	fmt.Printf("  xiaotu set auth.mtls.ca_cert_file %s/%s\n", dir, certs.CAFile)
	fmt.Println("\nThe same material works for the MCP server's mTLS (independent toggle):")
	fmt.Printf("  xiaotu set mcp.mtls.enabled true\n")
	fmt.Printf("  xiaotu set mcp.mtls.cert_file %s/%s\n", dir, certs.CertFile)
	fmt.Printf("  xiaotu set mcp.mtls.key_file %s/%s\n", dir, certs.KeyFile)
	fmt.Printf("  xiaotu set mcp.mtls.ca_cert_file %s/%s\n", dir, certs.CAFile)
	return nil
}
