//go:build e2e

package e2e

import (
	"context"
	"strings"
	"testing"

	pb "shodow/moonbunny/proto"
)

func TestLuaShellExec(t *testing.T) {
	requireReady(t)
	ec := pb.NewExecutionServiceClient(dialTrusted(t))
	resp, err := ec.Execute(context.Background(), &pb.ExecuteRequest{
		Source: `local out = system.execute("echo shell-works"); print(out)`,
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if !strings.Contains(resp.Result.Output, "shell-works") {
		t.Fatalf("shell output = %q", resp.Result.Output)
	}
}

func TestLuaFileIO(t *testing.T) {
	requireReady(t)
	ec := pb.NewExecutionServiceClient(dialTrusted(t))
	resp, err := ec.Execute(context.Background(), &pb.ExecuteRequest{
		Source: `io.write("/tmp/e2e_fileio", "roundtrip-data")
local data = io.read("/tmp/e2e_fileio")
print(data)`,
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if !strings.Contains(resp.Result.Output, "roundtrip-data") {
		t.Fatalf("file io output = %q", resp.Result.Output)
	}
}

func TestLuaNetwork(t *testing.T) {
	requireReady(t)
	ec := pb.NewExecutionServiceClient(dialTrusted(t))
	// collectorURL is injected as the Lua global E2E_COLLECTOR via Environment.
	resp, err := ec.Execute(context.Background(), &pb.ExecuteRequest{
		Source: `local body = network.get(E2E_COLLECTOR .. "/entries")
print(body)`,
		Environment: map[string]string{"E2E_COLLECTOR": collectorURL()},
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if !strings.HasPrefix(strings.TrimSpace(resp.Result.Output), "[") {
		t.Fatalf("network.get output not a JSON array: %q", resp.Result.Output)
	}
}

func TestLuaEnv(t *testing.T) {
	requireReady(t)
	ec := pb.NewExecutionServiceClient(dialTrusted(t))
	resp, err := ec.Execute(context.Background(), &pb.ExecuteRequest{
		Source: `system.setenv("E2E_FOO", "bar")
print(system.getenv("E2E_FOO"))`,
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if !strings.Contains(resp.Result.Output, "bar") {
		t.Fatalf("env output = %q", resp.Result.Output)
	}
}
