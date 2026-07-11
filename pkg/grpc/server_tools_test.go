package grpc_test

import (
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"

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

func TestUpdateTool(t *testing.T) {
	ctx, conn := newTestClient(t)
	sc := pb.NewScriptServiceClient(conn)
	tc := pb.NewToolRegistryServiceClient(conn)

	if _, err := sc.LoadScript(ctx, &pb.LoadScriptRequest{Name: "s", Source: `function f() return "ok" end`}); err != nil {
		t.Fatal(err)
	}
	if _, err := tc.RegisterTool(ctx, &pb.RegisterToolRequest{
		Name:         "t1",
		ScriptName:   "s",
		FunctionName: "f",
		Enabled:      true,
		Description:  "original",
		Category:     "net",
	}); err != nil {
		t.Fatal(err)
	}

	description := "updated"
	category := "fs"
	enabled := false
	schema := `{"type":"object"}`
	res, err := tc.UpdateTool(ctx, &pb.UpdateToolRequest{
		Name:        "t1",
		Description: &description,
		Category:    &category,
		Enabled:     &enabled,
		InputSchema: &schema,
		Metadata:    map[string]string{"k": "v"},
	})
	if err != nil {
		t.Fatalf("UpdateTool: %v", err)
	}
	if !res.Success {
		t.Fatalf("UpdateTool reported failure: %s", res.Message)
	}
	if res.Tool.Name != "t1" || res.Tool.Description != "updated" || res.Tool.Category != "fs" || res.Tool.Enabled {
		t.Fatalf("unexpected tool after update: %+v", res.Tool)
	}

	// Partial update: only description.
	newDesc := "partial"
	_, err = tc.UpdateTool(ctx, &pb.UpdateToolRequest{Name: "t1", Description: &newDesc})
	if err != nil {
		t.Fatalf("partial UpdateTool: %v", err)
	}
	det, _ := tc.GetToolDetails(ctx, &pb.GetToolDetailsRequest{Name: "t1"})
	if det.Info.Description != "partial" || det.Info.Category != "fs" {
		t.Fatalf("partial update overwrote other fields: %+v", det.Info)
	}
}

func TestUpdateToolNotFound(t *testing.T) {
	ctx, conn := newTestClient(t)
	tc := pb.NewToolRegistryServiceClient(conn)
	_, err := tc.UpdateTool(ctx, &pb.UpdateToolRequest{Name: "ghost"})
	requireCode(t, err, codes.NotFound)
}

func TestUpdateToolValidationErrors(t *testing.T) {
	ctx, conn := newTestClient(t)
	tc := pb.NewToolRegistryServiceClient(conn)
	_, err := tc.UpdateTool(ctx, &pb.UpdateToolRequest{})
	requireCode(t, err, codes.InvalidArgument)
}

func TestToolEventsViaStream(t *testing.T) {
	ctx, conn := newTestClient(t)
	sc := pb.NewScriptServiceClient(conn)
	tc := pb.NewToolRegistryServiceClient(conn)

	if _, err := sc.LoadScript(ctx, &pb.LoadScriptRequest{Name: "s", Source: `function f() return "ok" end`}); err != nil {
		t.Fatal(err)
	}

	stream, err := sc.StreamScriptUpdates(ctx, &emptypb.Empty{})
	if err != nil {
		t.Fatalf("StreamScriptUpdates: %v", err)
	}

	events := make(chan *pb.ScriptUpdateEvent, 10)
	go func() {
		for i := 0; i < 2; i++ {
			ev, err := stream.Recv()
			if err != nil {
				return
			}
			events <- ev
		}
	}()

	if _, err := tc.RegisterTool(ctx, &pb.RegisterToolRequest{Name: "evt", ScriptName: "s", FunctionName: "f", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := tc.UnregisterTool(ctx, &pb.UnregisterToolRequest{Name: "evt"}); err != nil {
		t.Fatal(err)
	}

	var got []*pb.ScriptUpdateEvent
	timer := time.NewTimer(3 * time.Second)
	defer timer.Stop()
	for len(got) < 2 {
		select {
		case ev := <-events:
			got = append(got, ev)
		case <-timer.C:
			t.Fatalf("expected at least 2 events, got %d", len(got))
		}
	}
	if got[0].EventType != pb.ScriptUpdateEvent_EVENT_TYPE_TOOL_REGISTERED {
		t.Fatalf("first event should be TOOL_REGISTERED, got %v", got[0].EventType)
	}
	if got[1].EventType != pb.ScriptUpdateEvent_EVENT_TYPE_TOOL_UNREGISTERED {
		t.Fatalf("second event should be TOOL_UNREGISTERED, got %v", got[1].EventType)
	}
}

func TestUnregisterToolResponseIncludesInfo(t *testing.T) {
	ctx, conn := newTestClient(t)
	sc := pb.NewScriptServiceClient(conn)
	tc := pb.NewToolRegistryServiceClient(conn)

	if _, err := sc.LoadScript(ctx, &pb.LoadScriptRequest{Name: "s", Source: `function f() return "ok" end`}); err != nil {
		t.Fatal(err)
	}
	if _, err := tc.RegisterTool(ctx, &pb.RegisterToolRequest{
		Name:         "info-tool",
		ScriptName:   "s",
		FunctionName: "f",
		Enabled:      true,
		Description:  "a test tool",
		Category:     "test",
	}); err != nil {
		t.Fatal(err)
	}

	res, err := tc.UnregisterTool(ctx, &pb.UnregisterToolRequest{Name: "info-tool"})
	if err != nil {
		t.Fatalf("UnregisterTool: %v", err)
	}
	if !res.Success {
		t.Fatalf("UnregisterTool reported failure: %s", res.Message)
	}
	if res.Tool == nil {
		t.Fatal("expected Tool in UnregisterToolResponse, got nil")
	}
	if res.Tool.Name != "info-tool" {
		t.Fatalf("expected tool name %q, got %q", "info-tool", res.Tool.Name)
	}
	if res.Tool.Description != "a test tool" {
		t.Fatalf("expected description %q, got %q", "a test tool", res.Tool.Description)
	}
}

func TestToolInputValidation_MissingRequired(t *testing.T) {
	ctx, conn := newTestClient(t)
	sc := pb.NewScriptServiceClient(conn)
	tc := pb.NewToolRegistryServiceClient(conn)

	if _, err := sc.LoadScript(ctx, &pb.LoadScriptRequest{
		Name: "v1", Source: `function f(t) return t.path end`,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := tc.RegisterTool(ctx, &pb.RegisterToolRequest{
		Name: "validate_test_missing_required", ScriptName: "v1", FunctionName: "f", Enabled: true,
		InputSchema: `{"required":["path"]}`,
	}); err != nil {
		t.Fatal(err)
	}
	_, err := tc.CallTool(ctx, &pb.CallToolRequest{Name: "validate_test_missing_required"})
	requireCode(t, err, codes.InvalidArgument)
}

func TestToolInputValidation_InvalidEnum(t *testing.T) {
	ctx, conn := newTestClient(t)
	sc := pb.NewScriptServiceClient(conn)
	tc := pb.NewToolRegistryServiceClient(conn)

	if _, err := sc.LoadScript(ctx, &pb.LoadScriptRequest{
		Name: "v2", Source: `function f(t) return t.mode end`,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := tc.RegisterTool(ctx, &pb.RegisterToolRequest{
		Name: "validate_test_enum", ScriptName: "v2", FunctionName: "f", Enabled: true,
		InputSchema: `{"properties":{"mode":{"type":"string","enum":["read","write"]}}}`,
	}); err != nil {
		t.Fatal(err)
	}
	_, err := tc.CallTool(ctx, &pb.CallToolRequest{
		Name: "validate_test_enum", Arguments: map[string]string{"mode": "delete"},
	})
	requireCode(t, err, codes.InvalidArgument)
}

func TestToolInputValidation_PatternMismatch(t *testing.T) {
	ctx, conn := newTestClient(t)
	sc := pb.NewScriptServiceClient(conn)
	tc := pb.NewToolRegistryServiceClient(conn)

	if _, err := sc.LoadScript(ctx, &pb.LoadScriptRequest{
		Name: "v3", Source: `function f(t) return t.name end`,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := tc.RegisterTool(ctx, &pb.RegisterToolRequest{
		Name: "validate_test_pattern", ScriptName: "v3", FunctionName: "f", Enabled: true,
		InputSchema: `{"properties":{"name":{"type":"string","pattern":"^[a-z]+$"}}}`,
	}); err != nil {
		t.Fatal(err)
	}
	_, err := tc.CallTool(ctx, &pb.CallToolRequest{
		Name: "validate_test_pattern", Arguments: map[string]string{"name": "UPPER"},
	})
	requireCode(t, err, codes.InvalidArgument)
}

func TestToolInputValidation_MinMaxLength(t *testing.T) {
	ctx, conn := newTestClient(t)
	sc := pb.NewScriptServiceClient(conn)
	tc := pb.NewToolRegistryServiceClient(conn)

	if _, err := sc.LoadScript(ctx, &pb.LoadScriptRequest{
		Name: "v4", Source: `function f(t) return t.tag end`,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := tc.RegisterTool(ctx, &pb.RegisterToolRequest{
		Name: "validate_test_minmax", ScriptName: "v4", FunctionName: "f", Enabled: true,
		InputSchema: `{"properties":{"tag":{"type":"string","minLength":2,"maxLength":5}}}`,
	}); err != nil {
		t.Fatal(err)
	}

	_, err := tc.CallTool(ctx, &pb.CallToolRequest{
		Name: "validate_test_minmax", Arguments: map[string]string{"tag": "a"},
	})
	requireCode(t, err, codes.InvalidArgument)

	_, err = tc.CallTool(ctx, &pb.CallToolRequest{
		Name: "validate_test_minmax", Arguments: map[string]string{"tag": "toolong"},
	})
	requireCode(t, err, codes.InvalidArgument)

	res, err := tc.CallTool(ctx, &pb.CallToolRequest{
		Name: "validate_test_minmax", Arguments: map[string]string{"tag": "ok"},
	})
	if err != nil {
		t.Fatalf("expected success for tag=ok, got: %v", err)
	}
	if !res.Success {
		t.Fatalf("expected success=true, got %+v", res)
	}
}

func TestToolInputValidation_EmptySchema(t *testing.T) {
	ctx, conn := newTestClient(t)
	sc := pb.NewScriptServiceClient(conn)
	tc := pb.NewToolRegistryServiceClient(conn)

	if _, err := sc.LoadScript(ctx, &pb.LoadScriptRequest{
		Name: "v5", Source: `function f(t) return "ok" end`,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := tc.RegisterTool(ctx, &pb.RegisterToolRequest{
		Name: "validate_test_empty_schema", ScriptName: "v5", FunctionName: "f", Enabled: true,
		InputSchema: "",
	}); err != nil {
		t.Fatal(err)
	}
	res, err := tc.CallTool(ctx, &pb.CallToolRequest{
		Name: "validate_test_empty_schema", Arguments: map[string]string{"any": "thing"},
	})
	if err != nil {
		t.Fatalf("expected success with empty schema, got: %v", err)
	}
	if !res.Success {
		t.Fatalf("expected success=true, got %+v", res)
	}
}

func TestToolInputValidation_InvalidSchemaJSON(t *testing.T) {
	ctx, conn := newTestClient(t)
	sc := pb.NewScriptServiceClient(conn)
	tc := pb.NewToolRegistryServiceClient(conn)

	if _, err := sc.LoadScript(ctx, &pb.LoadScriptRequest{
		Name: "v6", Source: `function f(t) return "ok" end`,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := tc.RegisterTool(ctx, &pb.RegisterToolRequest{
		Name: "validate_test_bad_json", ScriptName: "v6", FunctionName: "f", Enabled: true,
		InputSchema: "not-json",
	}); err != nil {
		t.Fatal(err)
	}
	res, err := tc.CallTool(ctx, &pb.CallToolRequest{
		Name: "validate_test_bad_json", Arguments: map[string]string{"foo": "bar"},
	})
	if err != nil {
		t.Fatalf("expected success with invalid schema JSON, got: %v", err)
	}
	if !res.Success {
		t.Fatalf("expected success=true, got %+v", res)
	}
}

func TestToolInputValidation_ValidArgsPass(t *testing.T) {
	ctx, conn := newTestClient(t)
	sc := pb.NewScriptServiceClient(conn)
	tc := pb.NewToolRegistryServiceClient(conn)

	if _, err := sc.LoadScript(ctx, &pb.LoadScriptRequest{
		Name: "v7", Source: `function f(t) return t.path .. ":" .. t.mode end`,
	}); err != nil {
		t.Fatal(err)
	}
	schema := `{"required":["path"],"properties":{"path":{"type":"string"},"mode":{"type":"string","enum":["read","write"],"pattern":"^[a-z]+$"}}}`
	if _, err := tc.RegisterTool(ctx, &pb.RegisterToolRequest{
		Name: "validate_test_valid_args", ScriptName: "v7", FunctionName: "f", Enabled: true,
		InputSchema: schema,
	}); err != nil {
		t.Fatal(err)
	}
	res, err := tc.CallTool(ctx, &pb.CallToolRequest{
		Name: "validate_test_valid_args", Arguments: map[string]string{"path": "/tmp", "mode": "read"},
	})
	if err != nil {
		t.Fatalf("expected success, got: %v", err)
	}
	if !res.Success {
		t.Fatalf("expected success=true, got %+v", res)
	}
}

func TestToolInputValidation_UnknownArgsAllowed(t *testing.T) {
	ctx, conn := newTestClient(t)
	sc := pb.NewScriptServiceClient(conn)
	tc := pb.NewToolRegistryServiceClient(conn)

	if _, err := sc.LoadScript(ctx, &pb.LoadScriptRequest{
		Name: "v8", Source: `function f(t) return t.path end`,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := tc.RegisterTool(ctx, &pb.RegisterToolRequest{
		Name: "validate_test_unknown_args", ScriptName: "v8", FunctionName: "f", Enabled: true,
		InputSchema: `{"required":["path"],"properties":{"path":{"type":"string"}}}`,
	}); err != nil {
		t.Fatal(err)
	}
	res, err := tc.CallTool(ctx, &pb.CallToolRequest{
		Name: "validate_test_unknown_args", Arguments: map[string]string{"path": "x", "foo": "bar"},
	})
	if err != nil {
		t.Fatalf("expected success with extra args, got: %v", err)
	}
	if !res.Success {
		t.Fatalf("expected success=true, got %+v", res)
	}
}
