//go:build e2e

package e2e

import (
	"context"
	"testing"

	pb "shodow/moonbunny/proto"
)

func TestMTLSHandshake(t *testing.T) {
	requireReady(t)
	ec := pb.NewExecutionServiceClient(dialTrusted(t))
	resp, err := ec.Execute(context.Background(), &pb.ExecuteRequest{Source: `print("over mtls")`})
	if err != nil {
		t.Fatalf("trusted client Execute failed: %v", err)
	}
	if resp.Result.Output != "over mtls\n" {
		t.Fatalf("output = %q", resp.Result.Output)
	}
}

func TestRogueClientRejected(t *testing.T) {
	requireReady(t)
	conn, err := dialRogue(t)
	if err != nil {
		t.Fatalf("dialRogue returned transport error before RPC: %v", err)
	}
	defer conn.Close()
	ec := pb.NewExecutionServiceClient(conn)
	// gRPC defers the TLS handshake to the first RPC. The server rejects the
	// rogue client cert, so the RPC must fail and must never succeed.
	_, err = ec.Execute(context.Background(), &pb.ExecuteRequest{Source: `print("nope")`})
	if err == nil {
		t.Fatal("rogue client RPC unexpectedly succeeded; server accepted an untrusted cert")
	}
}
