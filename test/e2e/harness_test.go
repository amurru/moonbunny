//go:build e2e

package e2e

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"

	pb "shodow/moonbunny/proto"
)

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func grpcAddr() string     { return env("MB_GRPC_ADDR", "localhost:50051") }
func mcpBase() string      { return "http://" + env("MB_MCP_ADDR", "localhost:50052") }
func collectorURL() string { return env("MB_COLLECTOR_URL", "http://localhost:8080") }

func loadClientTLS(certFile, keyFile, caFile string) credentials.TransportCredentials {
	cert, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		panic(fmt.Sprintf("load client keypair %s/%s: %v", certFile, keyFile, err))
	}
	caPEM, err := os.ReadFile(caFile)
	if err != nil {
		panic(fmt.Sprintf("read CA %s: %v", caFile, err))
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(caPEM) {
		panic(fmt.Sprintf("parse CA %s", caFile))
	}
	return credentials.NewTLS(&tls.Config{
		Certificates: []tls.Certificate{cert},
		RootCAs:      pool,
		ServerName:   "moonbunny",
		MinVersion:   tls.VersionTLS12,
	})
}

func dialTrusted(t *testing.T) *grpc.ClientConn {
	t.Helper()
	creds := loadClientTLS(env("MB_CLIENT_CERT", ""), env("MB_CLIENT_KEY", ""), env("MB_CA_CERT", ""))
	conn, err := grpc.NewClient(grpcAddr(), grpc.WithTransportCredentials(creds))
	if err != nil {
		t.Fatalf("dial trusted: %v", err)
	}
	t.Cleanup(func() { conn.Close() })
	return conn
}

func dialRogue(t *testing.T) (*grpc.ClientConn, error) {
	t.Helper()
	creds := loadClientTLS(env("MB_ROGUE_CLIENT_CERT", ""), env("MB_ROGUE_CLIENT_KEY", ""), env("MB_CA_CERT", ""))
	return grpc.NewClient(grpcAddr(), grpc.WithTransportCredentials(creds))
}

func waitFor(name string, timeout time.Duration, fn func() error) error {
	deadline := time.Now().Add(timeout)
	var lastErr error
	for time.Now().Before(deadline) {
		if err := fn(); err == nil {
			return nil
		} else {
			lastErr = err
			time.Sleep(200 * time.Millisecond)
		}
	}
	if lastErr == nil {
		return fmt.Errorf("timeout waiting for %s", name)
	}
	return fmt.Errorf("%s: %w", name, lastErr)
}

// requireReady fails the test fast if the harness is unreachable, so an
// infrastructure problem is not mistaken for a product failure.
func requireReady(t *testing.T) {
	t.Helper()
	conn := dialTrusted(t)
	sc := pb.NewStatusServiceClient(conn)
	if err := waitFor("grpc health", 40*time.Second, func() error {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		h, err := sc.GetHealth(ctx, &pb.HealthRequest{})
		if err != nil {
			return err
		}
		if h.Status != pb.HealthStatus_HEALTH_STATUS_SERVING {
			return fmt.Errorf("not serving: %v", h.Status)
		}
		return nil
	}); err != nil {
		t.Fatalf("harness unreachable: moonbunny never became healthy: %v", err)
	}
	if err := waitFor("collector http", 20*time.Second, func() error {
		resp, err := http.Get(collectorURL() + "/entries")
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("collector status %d", resp.StatusCode)
		}
		return nil
	}); err != nil {
		t.Fatalf("harness unreachable: collector never responded: %v", err)
	}
}

// mcpClient connects a fresh MCP client session to the server's /mcp endpoint
// over plain HTTP (e2e runs the MCP server without mTLS). The session is
// closed automatically.
func mcpClient(t *testing.T) *mcp.ClientSession {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	t.Cleanup(cancel)
	client := mcp.NewClient(&mcp.Implementation{Name: "e2e", Version: "0.0.1"}, nil)
	sess, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: mcpBase() + "/mcp"}, nil)
	if err != nil {
		t.Fatalf("mcp connect: %v", err)
	}
	t.Cleanup(func() { _ = sess.Close() })
	return sess
}

func mcpToolNames(t *testing.T) []string {
	t.Helper()
	sess := mcpClient(t)
	res, err := sess.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("mcp tools/list: %v", err)
	}
	names := make([]string, 0, len(res.Tools))
	for _, tool := range res.Tools {
		names = append(names, tool.Name)
	}
	return names
}

// mcpCallTool invokes a tool and returns its first text content.
func mcpCallTool(t *testing.T, name string, args map[string]any) string {
	t.Helper()
	sess := mcpClient(t)
	res, err := sess.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("mcp tools/call %s: %v", name, err)
	}
	if len(res.Content) == 0 {
		t.Fatalf("mcp tools/call %s: no content", name)
	}
	tc, ok := res.Content[0].(*mcp.TextContent)
	if !ok {
		t.Fatalf("mcp tools/call %s: unexpected content %T", name, res.Content[0])
	}
	return tc.Text
}

// waitForTool polls the MCP tool list until name is present (or absent),
// tolerating the asynchronous registry sync between gRPC and MCP.
func waitForTool(t *testing.T, name string, want bool) {
	t.Helper()
	if err := waitFor("tool "+name, 10*time.Second, func() error {
		sess, err := mcp.NewClient(&mcp.Implementation{Name: "e2e"}, nil).
			Connect(context.Background(), &mcp.StreamableClientTransport{Endpoint: mcpBase() + "/mcp"}, nil)
		if err != nil {
			return err
		}
		defer func() { _ = sess.Close() }()
		res, err := sess.ListTools(context.Background(), nil)
		if err != nil {
			return err
		}
		for _, tool := range res.Tools {
			if tool.Name == name {
				if want {
					return nil
				}
				return fmt.Errorf("tool %s still present", name)
			}
		}
		if want {
			return fmt.Errorf("tool %s not yet present", name)
		}
		return nil
	}); err != nil {
		t.Fatalf("tool %s present=%v: %v", name, want, err)
	}
}

func collectorEntries(t *testing.T) []map[string]any {
	t.Helper()
	resp, err := http.Get(collectorURL() + "/entries")
	if err != nil {
		t.Fatalf("collector entries: %v", err)
	}
	defer resp.Body.Close()
	var out []map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("collector decode: %v", err)
	}
	return out
}

func clearCollector(t *testing.T) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodDelete, collectorURL()+"/entries", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("collector clear: %v", err)
	}
	resp.Body.Close()
}

func pollCollectorMessage(t *testing.T, substr string) {
	t.Helper()
	if err := waitFor("collector message "+substr, 10*time.Second, func() error {
		for _, e := range collectorEntries(t) {
			if msg, _ := e["message"].(string); strings.Contains(msg, substr) {
				return nil
			}
		}
		return fmt.Errorf("not found yet")
	}); err != nil {
		t.Fatalf("telemetry: no packet matching %q: %v", substr, err)
	}
}
