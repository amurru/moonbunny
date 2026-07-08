package grpc_test

import (
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pb "shodow/moonbunny/proto"
)

// requireCode fails the test if err is nil or does not carry the expected code.
func requireCode(t *testing.T, err error, want codes.Code) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected %s error, got nil", want)
	}
	if got := status.Code(err); got != want {
		t.Fatalf("expected %s error, got %s (%v)", want, got, err)
	}
}

func TestRegisterAndCallTool(t *testing.T) {
	ctx, conn := newTestClient(t)
	sc := pb.NewScriptServiceClient(conn)
	tc := pb.NewToolRegistryServiceClient(conn)

	load, err := sc.LoadScript(ctx, &pb.LoadScriptRequest{
		Name:   "math",
		Source: `function add(t) return tostring(tonumber(t.a) + tonumber(t.b)) end`,
	})
	if err != nil {
		t.Fatalf("LoadScript: %v", err)
	}
	if !load.Success {
		t.Fatalf("LoadScript failed: %s", load.Message)
	}

	reg, err := tc.RegisterTool(ctx, &pb.RegisterToolRequest{
		Name:         "add",
		Description:  "add two numbers",
		ScriptName:   "math",
		FunctionName: "add",
		Enabled:      true,
		InputSchema:  `{"type":"object","properties":{"a":{"type":"number"},"b":{"type":"number"}}}`,
	})
	if err != nil {
		t.Fatalf("RegisterTool: %v", err)
	}
	if !reg.Success || reg.Tool.Name != "add" {
		t.Fatalf("unexpected register response: %+v", reg)
	}

	// ListTools reports it.
	list, err := tc.ListTools(ctx, &pb.ListToolsRequest{})
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	if list.TotalCount != 1 || list.Tools[0].Name != "add" {
		t.Fatalf("unexpected tool list: %+v", list)
	}

	// CallTool with named args (table on the Lua side).
	call, err := tc.CallTool(ctx, &pb.CallToolRequest{
		Name:      "add",
		Arguments: map[string]string{"a": "2", "b": "3"},
	})
	if err != nil {
		t.Fatalf("CallTool: %v", err)
	}
	if !call.Success || call.Result != "5" {
		t.Fatalf("CallTool result = %+v", call)
	}

	// GetToolDetails returns the stored schema.
	det, err := tc.GetToolDetails(ctx, &pb.GetToolDetailsRequest{Name: "add"})
	if err != nil {
		t.Fatalf("GetToolDetails: %v", err)
	}
	if det.Info.FunctionName != "add" || det.InputSchema == "" {
		t.Fatalf("unexpected tool details: %+v", det)
	}

	// Dry-run validates without executing.
	dry, err := tc.CallTool(ctx, &pb.CallToolRequest{
		Name:    "add",
		Options: &pb.ExecutionOptions{DryRun: true},
	})
	if err != nil {
		t.Fatalf("CallTool dry-run: %v", err)
	}
	if !dry.Success || dry.Result != "validated" {
		t.Fatalf("dry-run should validate without executing: %+v", dry)
	}
}

func TestCallToolNotFound(t *testing.T) {
	ctx, conn := newTestClient(t)
	tc := pb.NewToolRegistryServiceClient(conn)
	_, err := tc.CallTool(ctx, &pb.CallToolRequest{Name: "ghost", Arguments: map[string]string{}})
	requireCode(t, err, codes.NotFound)
}

func TestGetToolDetailsNotFound(t *testing.T) {
	ctx, conn := newTestClient(t)
	tc := pb.NewToolRegistryServiceClient(conn)
	_, err := tc.GetToolDetails(ctx, &pb.GetToolDetailsRequest{Name: "ghost"})
	requireCode(t, err, codes.NotFound)
}

func TestRegisterToolRequiresLoadedScript(t *testing.T) {
	ctx, conn := newTestClient(t)
	tc := pb.NewToolRegistryServiceClient(conn)
	_, err := tc.RegisterTool(ctx, &pb.RegisterToolRequest{
		Name:         "orphan",
		ScriptName:   "never-loaded",
		FunctionName: "f",
		Enabled:      true,
	})
	requireCode(t, err, codes.FailedPrecondition)
}

func TestRegisterToolDuplicate(t *testing.T) {
	ctx, conn := newTestClient(t)
	sc := pb.NewScriptServiceClient(conn)
	tc := pb.NewToolRegistryServiceClient(conn)

	if _, err := sc.LoadScript(ctx, &pb.LoadScriptRequest{Name: "s", Source: `function f() return "ok" end`}); err != nil {
		t.Fatal(err)
	}
	req := &pb.RegisterToolRequest{Name: "dup", ScriptName: "s", FunctionName: "f", Enabled: true}
	if _, err := tc.RegisterTool(ctx, req); err != nil {
		t.Fatalf("first RegisterTool: %v", err)
	}
	_, err := tc.RegisterTool(ctx, req)
	requireCode(t, err, codes.AlreadyExists)
}

func TestRegisterToolValidationErrors(t *testing.T) {
	ctx, conn := newTestClient(t)
	tc := pb.NewToolRegistryServiceClient(conn)

	cases := []struct {
		name string
		req  *pb.RegisterToolRequest
	}{
		{"missing name", &pb.RegisterToolRequest{ScriptName: "s", FunctionName: "f"}},
		{"missing function_name", &pb.RegisterToolRequest{Name: "t", ScriptName: "s"}},
		{"missing script_name", &pb.RegisterToolRequest{Name: "t", FunctionName: "f"}},
	}
	for _, c := range cases {
		c := c
		t.Run(c.name, func(t *testing.T) {
			_, err := tc.RegisterTool(ctx, c.req)
			requireCode(t, err, codes.InvalidArgument)
		})
	}
}

func TestCallToolDisabled(t *testing.T) {
	ctx, conn := newTestClient(t)
	sc := pb.NewScriptServiceClient(conn)
	tc := pb.NewToolRegistryServiceClient(conn)

	if _, err := sc.LoadScript(ctx, &pb.LoadScriptRequest{Name: "s", Source: `function f() return "ok" end`}); err != nil {
		t.Fatal(err)
	}
	// Enabled is false (proto3 zero value), so the tool is registered disabled.
	if _, err := tc.RegisterTool(ctx, &pb.RegisterToolRequest{Name: "off", ScriptName: "s", FunctionName: "f"}); err != nil {
		t.Fatal(err)
	}
	_, err := tc.CallTool(ctx, &pb.CallToolRequest{Name: "off"})
	requireCode(t, err, codes.FailedPrecondition)
}

func TestUnloadScriptCascadesTools(t *testing.T) {
	ctx, conn := newTestClient(t)
	sc := pb.NewScriptServiceClient(conn)
	tc := pb.NewToolRegistryServiceClient(conn)

	if _, err := sc.LoadScript(ctx, &pb.LoadScriptRequest{Name: "s", Source: `function f() return "ok" end`}); err != nil {
		t.Fatal(err)
	}
	if _, err := tc.RegisterTool(ctx, &pb.RegisterToolRequest{Name: "t1", ScriptName: "s", FunctionName: "f", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := tc.RegisterTool(ctx, &pb.RegisterToolRequest{Name: "t2", ScriptName: "s", FunctionName: "f", Enabled: true}); err != nil {
		t.Fatal(err)
	}

	unload, err := sc.UnloadScript(ctx, &pb.UnloadScriptRequest{Name: "s"})
	if err != nil {
		t.Fatalf("UnloadScript: %v", err)
	}
	if unload.Message == "unloaded" {
		t.Fatalf("expected cascade message, got %q", unload.Message)
	}

	list, _ := tc.ListTools(ctx, &pb.ListToolsRequest{})
	if list.TotalCount != 0 {
		t.Fatalf("tools should be cascade-removed, got %d", list.TotalCount)
	}
	// And calling a cascaded tool now resolves to NotFound (not FailedPrecondition).
	_, err = tc.CallTool(ctx, &pb.CallToolRequest{Name: "t1"})
	requireCode(t, err, codes.NotFound)
}

func TestListToolsFilters(t *testing.T) {
	ctx, conn := newTestClient(t)
	sc := pb.NewScriptServiceClient(conn)
	tc := pb.NewToolRegistryServiceClient(conn)

	if _, err := sc.LoadScript(ctx, &pb.LoadScriptRequest{Name: "s", Source: `function f() return "ok" end`}); err != nil {
		t.Fatal(err)
	}
	tools := []struct {
		name, category string
		enabled        bool
	}{
		{"a", "net", true},
		{"b", "net", false},
		{"c", "fs", true},
	}
	for _, tt := range tools {
		if _, err := tc.RegisterTool(ctx, &pb.RegisterToolRequest{
			Name: tt.name, Category: tt.category, ScriptName: "s", FunctionName: "f", Enabled: tt.enabled,
		}); err != nil {
			t.Fatal(err)
		}
	}

	all, _ := tc.ListTools(ctx, &pb.ListToolsRequest{})
	if all.TotalCount != 3 {
		t.Fatalf("expected 3 tools, got %d", all.TotalCount)
	}

	byCat, _ := tc.ListTools(ctx, &pb.ListToolsRequest{Category: "net"})
	if byCat.TotalCount != 2 {
		t.Fatalf("category filter: expected 2, got %d", byCat.TotalCount)
	}

	enabled, _ := tc.ListTools(ctx, &pb.ListToolsRequest{EnabledOnly: true})
	if enabled.TotalCount != 2 {
		t.Fatalf("enabled_only filter: expected 2, got %d", enabled.TotalCount)
	}

	byScript, _ := tc.ListTools(ctx, &pb.ListToolsRequest{ScriptName: "s"})
	if byScript.TotalCount != 3 {
		t.Fatalf("script_name filter: expected 3, got %d", byScript.TotalCount)
	}
}

func TestUnregisterTool(t *testing.T) {
	ctx, conn := newTestClient(t)
	sc := pb.NewScriptServiceClient(conn)
	tc := pb.NewToolRegistryServiceClient(conn)

	if _, err := sc.LoadScript(ctx, &pb.LoadScriptRequest{Name: "s", Source: `function f() return "ok" end`}); err != nil {
		t.Fatal(err)
	}
	if _, err := tc.RegisterTool(ctx, &pb.RegisterToolRequest{Name: "gone", ScriptName: "s", FunctionName: "f", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := tc.UnregisterTool(ctx, &pb.UnregisterToolRequest{Name: "gone"}); err != nil {
		t.Fatalf("UnregisterTool: %v", err)
	}
	_, err := tc.UnregisterTool(ctx, &pb.UnregisterToolRequest{Name: "gone"})
	requireCode(t, err, codes.NotFound)
}
