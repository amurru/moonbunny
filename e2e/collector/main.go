package main

import (
	"log"
	"net/http"
	"os"
)

func main() {
	udpAddr := envOrDefault("COLLECTOR_UDP_ADDR", ":5140")
	httpAddr := envOrDefault("COLLECTOR_HTTP_ADDR", ":8080")

	c := &Collector{}
	go func() {
		if err := c.listenUDP(udpAddr); err != nil {
			log.Fatalf("udp listen: %v", err)
		}
	}()

	log.Printf("collector HTTP on %s, UDP on %s", httpAddr, udpAddr)
	if err := http.ListenAndServe(httpAddr, c.handler()); err != nil {
		log.Fatal(err)
	}
}

func envOrDefault(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
