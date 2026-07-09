package main

import (
	"fmt"
	"log"
	"os"
)

func main() {
	dir := "e2e/certs"
	if v := os.Getenv("E2E_CERT_DIR"); v != "" {
		dir = v
	}
	if err := GenerateCerts(dir); err != nil {
		log.Fatalf("gen-certs: %v", err)
	}
	fmt.Printf("certificates written to %s\n", dir)
}
