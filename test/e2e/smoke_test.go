//go:build e2e

package e2e

import (
	"context"
	"testing"

	"google.golang.org/protobuf/types/known/emptypb"

	pb "shodow/moonbunny/proto"
)

func TestSmoke(t *testing.T) {
	requireReady(t)

	conn := dialTrusted(t)
	sc := pb.NewStatusServiceClient(conn)
	v, err := sc.GetVersion(context.Background(), &emptypb.Empty{})
	if err != nil {
		t.Fatalf("GetVersion: %v", err)
	}
	if v.Version == "" {
		t.Fatal("empty version")
	}
}
