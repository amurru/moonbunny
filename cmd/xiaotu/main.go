package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"shodow/moonbunny/pkg/config"
)

func main() {
	flag.Usage = func() {
		out := flag.CommandLine.Output()
		fmt.Fprintf(out, "Usage: xiaotu [command] [args]\n\n")
		fmt.Fprintf(out, "Commands:\n")
		fmt.Fprintf(out, "  configure        Interactive configuration setup (not yet implemented)\n")
		fmt.Fprintf(out, "  set <key> <val>  Set a configuration value (dotted key, e.g. grpc.port)\n")
		fmt.Fprintf(out, "  get <key>        Get a configuration value\n")
		fmt.Fprintf(out, "  show             Show current configuration as JSON\n")
		fmt.Fprintf(out, "  validate         Validate configuration\n")
		fmt.Fprintf(out, "  pack <binary>    Pack configuration into a moonbunny binary\n")
		fmt.Fprintf(out, "  unpack <binary>  Extract configuration from a moonbunny binary\n\n")
		fmt.Fprintf(out, "The config file is %s (override with MOONBUNNY_CONFIG).\n\n", config.DefaultConfigPath)
		fmt.Fprintf(out, "Examples:\n")
		fmt.Fprintf(out, "  xiaotu set grpc.port 50051\n")
		fmt.Fprintf(out, "  xiaotu set logging.remote_endpoint udp://localhost:5140\n")
		fmt.Fprintf(out, "  xiaotu set logging.remote_enabled true\n")
		fmt.Fprintf(out, "  xiaotu pack ./bin/moonbunny\n")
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
		fmt.Fprintf(os.Stderr, "Unknown command: %s\n\n", os.Args[1])
		flag.Usage()
		os.Exit(1)
	}
}

func fail(format string, a ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", a...)
	os.Exit(1)
}

func runConfigure() {
	fmt.Println("Interactive configuration is not yet implemented.")
	fmt.Println("Use individual commands to configure moonbunny:")
	fmt.Println("  xiaotu set grpc.port 50051")
	fmt.Println("  xiaotu set logging.remote_endpoint udp://admin.example.com:5140")
	fmt.Println("  xiaotu set logging.remote_enabled true")
	fmt.Println("  xiaotu show")
	fmt.Println("  xiaotu validate")
	fmt.Println("  xiaotu pack ./bin/moonbunny")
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
