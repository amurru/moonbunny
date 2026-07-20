// Package grpc implements moonbunny's gRPC server. It hosts the ScriptService,
// ExecutionService, StatusService, and ToolRegistryService defined in
// proto/moonbunny.proto, backed by an embedded Lua engine. All five generated
// services are registered, including PolicyService: policies are stored,
// audited, and enforced against execution when bound via
// ExecuteRequest.policy_override. SP2 enforces the quantitative limits
// (max_execution_time, max_file_operations, max_network_connections); SP3
// enforces the capability/sandbox fields (enable_sandbox preset, restrict
// filesystem + fs_allow allowlist, restrict_network, and module allow/block via
// per-execution global snapshot/restore). Only max_memory_mb remains advisory
// (gopher-lua has no memory primitive).
package grpc

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"fmt"
	"net"
	"os"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	"shodow/moonbunny/pkg/config"
	"shodow/moonbunny/pkg/lua"
	policystore "shodow/moonbunny/pkg/policy"
	"shodow/moonbunny/pkg/remote"
	pb "shodow/moonbunny/proto"
)

const (
	serverVersion = "0.1.0"
	maxHistory    = 1000 // bound on retained execution records
	previewLen    = 256  // output preview length for status responses
)

// Server hosts the moonbunny gRPC services over a single embedded Lua VM.
type Server struct {
	pb.UnimplementedScriptServiceServer
	pb.UnimplementedExecutionServiceServer
	pb.UnimplementedStatusServiceServer
	pb.UnimplementedToolRegistryServiceServer
	pb.UnimplementedPolicyServiceServer

	cfg           *config.Config
	engine        *lua.Engine
	logger        *remote.RemoteLogger
	clientTracker *ClientTracker

	ln      net.Listener
	srv     *grpc.Server
	mu      sync.RWMutex
	scripts map[string]*storedScript
	tools   map[string]*storedTool
	policy  policystore.Store

	startedAt time.Time
	requests  int64

	execMu       sync.Mutex
	executions   []*executionRecord
	execCounters execCounters

	activeMu         sync.Mutex
	activeExecutions map[string]*activeExecution

	scriptUpdateMu      sync.RWMutex
	scriptUpdateSubs    map[string]chan *pb.ScriptUpdateEvent
	scriptUpdateCounter int64
}

// execCounters holds aggregate execution statistics, guarded by execMu.
type execCounters struct {
	total         int64
	successful    int64
	failed        int64
	cancelled     int64
	timeout       int64
	totalDuration time.Duration
	maxDuration   time.Duration
	byScript      map[string]int64
}

type executionRecord struct {
	id            string
	scriptName    string
	functionName  string
	status        pb.ExecutionStatus
	startedAt     time.Time
	duration      time.Duration
	succeeded     bool
	outputPreview string
}

type activeExecution struct {
	id           string
	scriptName   string
	functionName string
	startedAt    time.Time
	cancel       context.CancelFunc
	done         chan struct{}
	result       *pb.ExecutionResult
}

// storedScript is the registry entry for a loaded script.
type storedScript struct {
	name   string
	source string
	hash   string
	loaded time.Time
}

// storedTool is the registry entry for a registered tool. It references a
// loaded script (by name) and the function within it that CallTool invokes.
type storedTool struct {
	name         string
	description  string
	category     string
	scriptName   string
	functionName string
	inputSchema  string // JSON Schema string describing the tool's named args
	outputSchema string // JSON Schema string for the result (not yet populated)
	enabled      bool
	metadata     map[string]string
	registeredAt time.Time
}

func (t *storedTool) toProto() *pb.ToolInfo {
	return &pb.ToolInfo{
		Name:         t.name,
		Description:  t.description,
		Category:     t.category,
		ScriptName:   t.scriptName,
		FunctionName: t.functionName,
		Enabled:      t.enabled,
		RegisteredAt: timestamppb.New(t.registeredAt),
	}
}

func (s *Server) addScriptUpdateSubscriber() (string, chan *pb.ScriptUpdateEvent) {
	id := fmt.Sprintf("sub_%d", atomic.AddInt64(&s.scriptUpdateCounter, 1))
	ch := make(chan *pb.ScriptUpdateEvent, 64)
	s.scriptUpdateMu.Lock()
	s.scriptUpdateSubs[id] = ch
	s.scriptUpdateMu.Unlock()
	return id, ch
}

func (s *Server) removeScriptUpdateSubscriber(id string) {
	s.scriptUpdateMu.Lock()
	if ch, ok := s.scriptUpdateSubs[id]; ok {
		close(ch)
		delete(s.scriptUpdateSubs, id)
	}
	s.scriptUpdateMu.Unlock()
}

func (s *Server) broadcastScriptUpdate(event *pb.ScriptUpdateEvent) {
	s.scriptUpdateMu.RLock()
	defer s.scriptUpdateMu.RUnlock()
	for _, ch := range s.scriptUpdateSubs {
		select {
		case ch <- event:
		default:
		}
	}
}

// NotifyToolChanges reports when the set of registered tools may have changed,
// for in-process consumers such as the MCP server. It adapts the internal
// script-update subscription into a primitive signal channel: a value is sent
// whenever a tool is registered, unregistered, or a script is unloaded (which
// also removes its tools). Consumers should re-read the ToolRegistry and
// reconcile by diffing, rather than trusting event names.
//
// The returned cancel func unsubscribes and closes the channel; call it at
// most once. This is intentionally primitive-typed so pkg/mcp can consume it
// without importing proto types.
func (s *Server) NotifyToolChanges() (<-chan struct{}, func()) {
	id, ch := s.addScriptUpdateSubscriber()
	out := make(chan struct{}, 16)
	done := make(chan struct{})
	go func() {
		defer close(out)
		for {
			select {
			case ev, ok := <-ch:
				if !ok {
					return
				}
				if ev == nil {
					continue
				}
				switch ev.EventType {
				case pb.ScriptUpdateEvent_EVENT_TYPE_TOOL_REGISTERED,
					pb.ScriptUpdateEvent_EVENT_TYPE_TOOL_UNREGISTERED,
					pb.ScriptUpdateEvent_EVENT_TYPE_UNLOADED:
					select {
					case out <- struct{}{}:
					default:
					}
				}
			case <-done:
				return
			}
		}
	}()
	return out, func() {
		close(done)
		s.removeScriptUpdateSubscriber(id)
	}
}

// SetLogger attaches a remote UDP logger for lifecycle/execution telemetry.
// Safe to call with nil to disable remote logging.
func (s *Server) SetLogger(l *remote.RemoteLogger) {
	s.logger = l
}

// log emits a remote log entry when a logger is attached; otherwise a no-op.
func (s *Server) log(level remote.LogLevel, msg string) {
	if s.logger == nil {
		return
	}
	s.logger.Log(level, msg, nil)
}

// NewServer constructs the gRPC server and the backing Lua engine. The engine
// is created eagerly so handlers can be exercised directly (e.g. in tests)
// without calling Start.
func NewServer(cfg *config.Config) (*Server, error) {
	if cfg == nil {
		return nil, fmt.Errorf("config cannot be nil")
	}

	engine, err := lua.NewEngine()
	if err != nil {
		return nil, fmt.Errorf("create lua engine: %w", err)
	}
	// Full-system-access modules, per the project's security-tool design.
	engine.RegisterSystemModule()
	engine.RegisterIOModule()
	engine.RegisterNetworkModule()

	ps := policystore.NewMemoryStore()
	if cfg.Policy != nil {
		defs := make([]policystore.Policy, 0, len(cfg.Policy.Policies))
		for _, d := range cfg.Policy.Policies {
			p, err := configToPolicy(d)
			if err != nil {
				fmt.Printf("policy: skipping %q: %v\n", d.Name, err)
				continue
			}
			defs = append(defs, p)
		}
		for _, name := range ps.SeedBase(defs) {
			fmt.Printf("policy: skipping invalid base policy %q\n", name)
		}
	}

	return &Server{
		cfg:              cfg,
		engine:           engine,
		clientTracker:    NewClientTracker(),
		scripts:          make(map[string]*storedScript),
		tools:            make(map[string]*storedTool),
		policy:           ps,
		startedAt:        time.Now(),
		execCounters:     execCounters{byScript: make(map[string]int64)},
		activeExecutions: make(map[string]*activeExecution),
		scriptUpdateSubs: make(map[string]chan *pb.ScriptUpdateEvent),
	}, nil
}

// Start binds the TCP listener and serves gRPC. Returns once the server is
// listening; serving continues in a background goroutine until Stop.
func (s *Server) Start() error {
	addr := fmt.Sprintf("%s:%d", s.cfg.GRPC.Host, s.cfg.GRPC.Port)
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("failed to listen on %s: %w", addr, err)
	}
	s.ln = ln

	g, err := s.NewGRPCServer()
	if err != nil {
		return err
	}
	s.srv = g

	fmt.Printf("gRPC server listening on %s\n", addr)
	s.log(remote.LevelInfo, fmt.Sprintf("gRPC server listening on %s", addr))
	go func() {
		if err := s.srv.Serve(ln); err != nil {
			s.log(remote.LevelError, fmt.Sprintf("gRPC server error: %v", err))
		}
	}()
	return nil
}

// NewGRPCServer builds a grpc.Server with the standard options (request-counting
// interceptor, mTLS if configured) and registers all implemented services. Start
// uses this internally; tests use it to serve over an in-memory listener so the
// interceptor is exercised identically to production.
func (s *Server) NewGRPCServer() (*grpc.Server, error) {
	opts := []grpc.ServerOption{grpc.UnaryInterceptor(s.trackAndCountRequest)}
	if creds, err := s.transportCredentials(); err != nil {
		return nil, err
	} else if creds != nil {
		opts = append(opts, grpc.Creds(creds))
	}
	g := grpc.NewServer(opts...)
	pb.RegisterScriptServiceServer(g, s)
	pb.RegisterExecutionServiceServer(g, s)
	pb.RegisterStatusServiceServer(g, s)
	pb.RegisterToolRegistryServiceServer(g, s)
	pb.RegisterPolicyServiceServer(g, s)
	return g, nil
}

// trackAndCountRequest is a unary interceptor that tallies every RPC for stats and tracks client activity.
func (s *Server) trackAndCountRequest(ctx context.Context, req interface{}, _ *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (interface{}, error) {
	atomic.AddInt64(&s.requests, 1)
	s.clientTracker.TrackClient(ctx, "", "")
	return handler(ctx, req)
}

// transportCredentials returns mTLS credentials when configured, nil for plain
// TCP, or an error if mTLS is enabled but the cert material cannot be loaded.
func (s *Server) transportCredentials() (credentials.TransportCredentials, error) {
	if s.cfg.Auth == nil || !s.cfg.Auth.MTLS.Enabled {
		return nil, nil
	}
	m := s.cfg.Auth.MTLS

	cert, err := tls.LoadX509KeyPair(m.CertFile, m.KeyFile)
	if err != nil {
		return nil, fmt.Errorf("load server keypair: %w", err)
	}

	caPEM, err := os.ReadFile(m.CACertFile)
	if err != nil {
		return nil, fmt.Errorf("read CA cert: %w", err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(caPEM) {
		return nil, fmt.Errorf("failed to parse CA cert %s", m.CACertFile)
	}

	return credentials.NewTLS(&tls.Config{
		Certificates: []tls.Certificate{cert},
		ClientAuth:   tls.RequireAndVerifyClientCert,
		ClientCAs:    pool,
		MinVersion:   tls.VersionTLS12,
	}), nil
}

// Addr returns the bound address (useful after Start), or empty if not listening.
func (s *Server) Addr() string {
	if s.ln == nil {
		return ""
	}
	return s.ln.Addr().String()
}

// Stop performs a graceful shutdown of the gRPC server and closes the engine.
func (s *Server) Stop() error {
	s.log(remote.LevelInfo, "gRPC server stopping")
	if s.srv != nil {
		s.srv.GracefulStop()
	}
	if s.engine != nil {
		s.engine.Close()
	}
	fmt.Println("gRPC server stopped")
	return nil
}

// ============================================================================
// ScriptService
// ============================================================================

func (s *Server) ListScripts(_ context.Context, req *pb.ListScriptsRequest) (*pb.ListScriptsResponse, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	out := make([]*pb.ScriptInfo, 0, len(s.scripts))
	for _, sc := range s.scripts {
		if req.Filter != "" && !strings.Contains(sc.name, req.Filter) {
			continue
		}
		out = append(out, sc.toProto())
	}
	return &pb.ListScriptsResponse{
		Scripts:    out,
		TotalCount: int32(len(out)),
	}, nil
}

func (s *Server) LoadScript(_ context.Context, req *pb.LoadScriptRequest) (*pb.LoadScriptResponse, error) {
	if req.Name == "" {
		return nil, status.Error(codes.InvalidArgument, "name is required")
	}
	source, err := s.resolveSource(req.Name, req.Source, req.Path)
	if err != nil {
		return nil, err
	}

	if _, err := s.engine.Execute(context.Background(), source); err != nil {
		s.log(remote.LevelWarn, fmt.Sprintf("load failed for %q: %v", req.Name, err))
		return &pb.LoadScriptResponse{
			Success: false,
			Message: fmt.Sprintf("load failed: %v", err),
		}, nil
	}

	sc := &storedScript{
		name:   req.Name,
		source: source,
		hash:   hashScript(source),
		loaded: time.Now(),
	}

	s.mu.Lock()
	s.scripts[req.Name] = sc
	s.mu.Unlock()

	s.broadcastScriptUpdate(&pb.ScriptUpdateEvent{
		EventType:  pb.ScriptUpdateEvent_EVENT_TYPE_LOADED,
		ScriptName: req.Name,
		ScriptInfo: sc.toProto(),
		Timestamp:  timestamppb.Now(),
	})

	return &pb.LoadScriptResponse{
		Script:  sc.toProtoWithTags(req.Metadata),
		Success: true,
		Message: "loaded",
	}, nil
}

func (s *Server) UnloadScript(_ context.Context, req *pb.UnloadScriptRequest) (*pb.UnloadScriptResponse, error) {
	if req.Name == "" {
		return nil, status.Error(codes.InvalidArgument, "name is required")
	}
	s.mu.Lock()
	_, ok := s.scripts[req.Name]
	delete(s.scripts, req.Name)
	// Cascade: drop any tools that referenced the unloaded script so CallTool
	// can never resolve a tool whose backing script is gone.
	removed := 0
	for tName, t := range s.tools {
		if t.scriptName == req.Name {
			delete(s.tools, tName)
			removed++
		}
	}
	s.mu.Unlock()
	s.broadcastScriptUpdate(&pb.ScriptUpdateEvent{
		EventType:  pb.ScriptUpdateEvent_EVENT_TYPE_UNLOADED,
		ScriptName: req.Name,
		Timestamp:  timestamppb.Now(),
	})
	if !ok {
		return nil, status.Errorf(codes.NotFound, "script %q not found", req.Name)
	}
	// Note: definitions already in the shared VM are not torn down; unloading
	// only removes the script from the registry.
	msg := "unloaded"
	if removed > 0 {
		msg = fmt.Sprintf("unloaded; removed %d tool(s)", removed)
	}
	return &pb.UnloadScriptResponse{Success: true, Message: msg}, nil
}

func (s *Server) ReloadScript(_ context.Context, req *pb.ReloadScriptRequest) (*pb.ReloadScriptResponse, error) {
	s.mu.Lock()
	sc, ok := s.scripts[req.Name]
	s.mu.Unlock()
	if !ok {
		return nil, status.Errorf(codes.NotFound, "script %q not found", req.Name)
	}
	if _, err := s.engine.Execute(context.Background(), sc.source); err != nil {
		return &pb.ReloadScriptResponse{
			Success: false,
			Message: fmt.Sprintf("reload failed: %v", err),
		}, nil
	}
	sc.loaded = time.Now()
	s.broadcastScriptUpdate(&pb.ScriptUpdateEvent{
		EventType:  pb.ScriptUpdateEvent_EVENT_TYPE_RELOADED,
		ScriptName: req.Name,
		ScriptInfo: sc.toProto(),
		Timestamp:  timestamppb.Now(),
	})
	return &pb.ReloadScriptResponse{Script: sc.toProto(), Success: true, Message: "reloaded"}, nil
}

func (s *Server) StreamScriptUpdates(_ *emptypb.Empty, stream pb.ScriptService_StreamScriptUpdatesServer) error {
	id, ch := s.addScriptUpdateSubscriber()
	defer s.removeScriptUpdateSubscriber(id)

	for {
		select {
		case event, ok := <-ch:
			if !ok {
				return nil
			}
			if err := stream.Send(event); err != nil {
				return err
			}
		case <-stream.Context().Done():
			return stream.Context().Err()
		}
	}
}

func (s *Server) GetScriptInfo(_ context.Context, req *pb.GetScriptInfoRequest) (*pb.GetScriptInfoResponse, error) {
	s.mu.RLock()
	sc, ok := s.scripts[req.Name]
	s.mu.RUnlock()
	if !ok {
		return nil, status.Errorf(codes.NotFound, "script %q not found", req.Name)
	}
	return &pb.GetScriptInfoResponse{Script: sc.toProto()}, nil
}

func (s *Server) ValidateScript(_ context.Context, req *pb.ValidateScriptRequest) (*pb.ValidateScriptResponse, error) {
	source, err := s.resolveSource(req.Name, req.Source, req.Path)
	if err != nil {
		return nil, err
	}
	if err := s.engine.Validate(source); err != nil {
		return &pb.ValidateScriptResponse{
			Valid: false,
			Errors: []*pb.SyntaxError{
				{Message: err.Error()},
			},
		}, nil
	}
	return &pb.ValidateScriptResponse{Valid: true}, nil
}

// ============================================================================
// ToolRegistryService
// ============================================================================

// resolveTool looks up an enabled tool and the source of its backing script
// under a read lock. Returns a gRPC status error (NotFound / FailedPrecondition)
// if the tool is missing, disabled, or its script is no longer loaded. The
// status error is also usable as a plain error by in-process callers (MCP).
func (s *Server) resolveTool(name string) (*storedTool, string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	t, ok := s.tools[name]
	if !ok {
		return nil, "", status.Errorf(codes.NotFound, "tool %q not found", name)
	}
	if !t.enabled {
		return nil, "", status.Errorf(codes.FailedPrecondition, "tool %q is disabled", name)
	}
	sc, ok := s.scripts[t.scriptName]
	if !ok {
		return nil, "", status.Errorf(codes.FailedPrecondition, "script %q for tool %q is not loaded", t.scriptName, name)
	}
	return t, sc.source, nil
}

func (s *Server) RegisterTool(_ context.Context, req *pb.RegisterToolRequest) (*pb.RegisterToolResponse, error) {
	if req.Name == "" {
		return nil, status.Error(codes.InvalidArgument, "name is required")
	}
	if req.FunctionName == "" {
		return nil, status.Error(codes.InvalidArgument, "function_name is required")
	}
	if req.ScriptName == "" {
		return nil, status.Error(codes.InvalidArgument, "script_name is required (load the script first)")
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.tools[req.Name]; exists {
		return nil, status.Errorf(codes.AlreadyExists, "tool %q already registered", req.Name)
	}
	sc, ok := s.scripts[req.ScriptName]
	if !ok {
		return nil, status.Errorf(codes.FailedPrecondition, "script %q is not loaded; load it before registering a tool", req.ScriptName)
	}
	// Compile-check so a broken script fails registration early.
	if err := s.engine.Validate(sc.source); err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "script %q does not compile: %v", req.ScriptName, err)
	}

	t := &storedTool{
		name:         req.Name,
		description:  req.Description,
		category:     req.Category,
		scriptName:   req.ScriptName,
		functionName: req.FunctionName,
		inputSchema:  req.InputSchema,
		enabled:      req.Enabled,
		metadata:     req.Metadata,
		registeredAt: time.Now(),
	}
	s.tools[req.Name] = t
	s.broadcastScriptUpdate(&pb.ScriptUpdateEvent{
		EventType:  pb.ScriptUpdateEvent_EVENT_TYPE_TOOL_REGISTERED,
		ScriptName: req.Name,
		Timestamp:  timestamppb.Now(),
	})
	s.log(remote.LevelInfo, fmt.Sprintf("registered tool %q (script=%s fn=%s)", req.Name, req.ScriptName, req.FunctionName))
	return &pb.RegisterToolResponse{Tool: t.toProto(), Success: true, Message: "registered"}, nil
}

func (s *Server) UnregisterTool(_ context.Context, req *pb.UnregisterToolRequest) (*pb.UnregisterToolResponse, error) {
	if req.Name == "" {
		return nil, status.Error(codes.InvalidArgument, "name is required")
	}
	s.mu.Lock()
	t, ok := s.tools[req.Name]
	if ok {
		delete(s.tools, req.Name)
	}
	s.mu.Unlock()
	if !ok {
		return nil, status.Errorf(codes.NotFound, "tool %q not found", req.Name)
	}
	s.broadcastScriptUpdate(&pb.ScriptUpdateEvent{
		EventType:  pb.ScriptUpdateEvent_EVENT_TYPE_TOOL_UNREGISTERED,
		ScriptName: req.Name,
		Timestamp:  timestamppb.Now(),
	})
	s.log(remote.LevelInfo, fmt.Sprintf("unregistered tool %q", req.Name))
	return &pb.UnregisterToolResponse{Success: true, Message: "unregistered", Tool: t.toProto()}, nil
}

func (s *Server) UpdateTool(_ context.Context, req *pb.UpdateToolRequest) (*pb.UpdateToolResponse, error) {
	if req.Name == "" {
		return nil, status.Error(codes.InvalidArgument, "name is required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.tools[req.Name]
	if !ok {
		return nil, status.Errorf(codes.NotFound, "tool %q not found", req.Name)
	}
	if req.Description != nil {
		t.description = req.GetDescription()
	}
	if req.Category != nil {
		t.category = req.GetCategory()
	}
	if req.InputSchema != nil {
		t.inputSchema = req.GetInputSchema()
	}
	if req.Enabled != nil {
		t.enabled = req.GetEnabled()
	}
	if len(req.Metadata) > 0 {
		if t.metadata == nil {
			t.metadata = make(map[string]string)
		}
		for k, v := range req.Metadata {
			t.metadata[k] = v
		}
	}
	return &pb.UpdateToolResponse{Tool: t.toProto(), Success: true, Message: "updated"}, nil
}

func (s *Server) ListTools(_ context.Context, req *pb.ListToolsRequest) (*pb.ListToolsResponse, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	names := make([]string, 0, len(s.tools))
	for name, t := range s.tools {
		if req.Category != "" && t.category != req.Category {
			continue
		}
		if req.ScriptName != "" && t.scriptName != req.ScriptName {
			continue
		}
		if req.EnabledOnly && !t.enabled {
			continue
		}
		names = append(names, name)
	}
	sort.Strings(names)

	out := make([]*pb.ToolInfo, 0, len(names))
	for _, name := range names {
		out = append(out, s.tools[name].toProto())
	}
	return &pb.ListToolsResponse{Tools: out, TotalCount: int32(len(out))}, nil
}

func (s *Server) GetToolDetails(_ context.Context, req *pb.GetToolDetailsRequest) (*pb.GetToolDetailsResponse, error) {
	if req.Name == "" {
		return nil, status.Error(codes.InvalidArgument, "name is required")
	}
	s.mu.RLock()
	t, ok := s.tools[req.Name]
	s.mu.RUnlock()
	if !ok {
		return nil, status.Errorf(codes.NotFound, "tool %q not found", req.Name)
	}
	// Examples are intentionally empty: no RPC populates them yet.
	return &pb.GetToolDetailsResponse{
		Info:         t.toProto(),
		InputSchema:  t.inputSchema,
		OutputSchema: t.outputSchema,
	}, nil
}

// CallTool resolves and invokes a registered tool. Resolution failures (tool
// missing/disabled, backing script gone) are returned as gRPC status errors;
// Lua runtime failures are returned in the response with Success=false, mirroring
// ExecutionService.Execute.
func (s *Server) CallTool(ctx context.Context, req *pb.CallToolRequest) (*pb.CallToolResponse, error) {
	if req.Name == "" {
		return nil, status.Error(codes.InvalidArgument, "name is required")
	}
	t, source, err := s.resolveTool(req.Name)
	if err != nil {
		return nil, err
	}

	if verr := validateToolInput(t.inputSchema, req.Arguments); verr != nil {
		return nil, status.Errorf(codes.InvalidArgument, "invalid arguments: %v", verr)
	}

	start := time.Now()

	// Dry-run: validate the backing script compiles without executing it.
	if req.Options != nil && req.Options.DryRun {
		if verr := s.engine.Validate(source); verr != nil {
			return &pb.CallToolResponse{
				Success:       false,
				Error:         verr.Error(),
				ExecutionTime: durationpb.New(time.Since(start)),
			}, nil
		}
		return &pb.CallToolResponse{
			Success:       true,
			Result:        "validated",
			ExecutionTime: durationpb.New(time.Since(start)),
		}, nil
	}

	out, runErr := s.engine.CallFunctionTable(ctx, source, t.functionName, req.Arguments)
	dur := time.Since(start)
	if runErr != nil {
		s.log(remote.LevelError, fmt.Sprintf("call tool %q failed: %v", req.Name, runErr))
		return &pb.CallToolResponse{
			Success:       false,
			Error:         runErr.Error(),
			ExecutionTime: durationpb.New(dur),
		}, nil
	}
	s.log(remote.LevelInfo, fmt.Sprintf("called tool %q in %s", req.Name, dur))
	return &pb.CallToolResponse{
		Success:       true,
		Result:        out,
		ExecutionTime: durationpb.New(dur),
	}, nil
}

// --- In-process registry access (consumed by the MCP server) ---------------
//
// These exported helpers expose the registry via primitive types only, so the
// MCP package can depend on the interface without importing gRPC/proto types.
// grpc.Server satisfies mcp.ToolRegistry structurally.

// RegisteredToolNames returns the names of all registered tools, sorted.
func (s *Server) RegisteredToolNames() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	names := make([]string, 0, len(s.tools))
	for name := range s.tools {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// RegisteredTool returns the description and JSON input schema for an enabled
// tool. ok is false if the tool does not exist or is disabled.
func (s *Server) RegisteredTool(name string) (description, inputSchema string, ok bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	t, exists := s.tools[name]
	if !exists || !t.enabled {
		return "", "", false
	}
	return t.description, t.inputSchema, true
}

// CallRegisteredTool invokes a registered tool by name with named string
// arguments. This is the non-dry-run form used by the MCP tools/call path.
func (s *Server) CallRegisteredTool(name string, args map[string]string) (string, error) {
	t, source, err := s.resolveTool(name)
	if err != nil {
		return "", err
	}
	return s.engine.CallFunctionTable(context.Background(), source, t.functionName, args)
}

// ============================================================================
// ExecutionService
// ============================================================================

// Execute runs a single request synchronously and records it in the history.
func (s *Server) Execute(gctx context.Context, req *pb.ExecuteRequest) (*pb.ExecuteResponse, error) {
	source, err := s.resolveSource(req.ScriptName, req.Source, "")
	if err != nil {
		execID := fmt.Sprintf("exec-%d", time.Now().UnixNano())
		result := &pb.ExecutionResult{
			Status:      pb.ExecutionStatus_EXECUTION_STATUS_FAILED,
			Error:       err.Error(),
			StartedAt:   timestamppb.Now(),
			CompletedAt: timestamppb.Now(),
		}
		s.record(execID, req, result, time.Now())
		return &pb.ExecuteResponse{ExecutionId: execID, Result: result}, nil
	}

	ctx, cancel, enf, pol, perr := s.prepareExecCtx(req)
	if perr != nil {
		return nil, perr
	}

	execID := fmt.Sprintf("exec-%d", time.Now().UnixNano())
	ae := &activeExecution{
		id:           execID,
		scriptName:   req.ScriptName,
		functionName: req.FunctionName,
		startedAt:    time.Now(),
		cancel:       cancel,
		done:         make(chan struct{}),
	}

	s.activeMu.Lock()
	s.activeExecutions[execID] = ae
	s.activeMu.Unlock()

	go func() {
		defer close(ae.done)
		resp := s.executeOne(ctx, source, req)
		ae.result = resp.Result
		s.recordPolicyViolations(gctx, enf, pol, ctx, req)
		s.record(execID, req, resp.Result, ae.startedAt)
		s.activeMu.Lock()
		delete(s.activeExecutions, execID)
		s.activeMu.Unlock()
	}()

	<-ae.done
	return &pb.ExecuteResponse{ExecutionId: execID, Result: ae.result}, nil
}

// ExecuteStream runs a script and streams captured output line-by-line as OUTPUT
// events, finishing with a single COMPLETE event carrying the full result. If the
// client is slow, intermediate lines are dropped (the COMPLETE event always has
// the complete output). Function-call streaming is not supported: requests with
// FunctionName run as the whole script.
func (s *Server) ExecuteStream(req *pb.ExecuteRequest, stream pb.ExecutionService_ExecuteStreamServer) error {
	source, err := s.resolveSource(req.ScriptName, req.Source, "")
	if err != nil {
		return err
	}

	for k, v := range req.Environment {
		s.engine.SetGlobal(k, v)
	}

	lines := make(chan string, 64)
	type runResult struct {
		output string
		err    error
	}
	resCh := make(chan runResult, 1)

	s.engine.SetOutputSink(func(line string) {
		select {
		case lines <- line:
		default:
		}
	})
	defer s.engine.SetOutputSink(nil)

	gctx := stream.Context()
	ctx, cancel, enf, pol, perr := s.prepareExecCtx(req)
	if perr != nil {
		return perr
	}

	execID := fmt.Sprintf("exec-%d", time.Now().UnixNano())
	start := time.Now()
	ae := &activeExecution{
		id:           execID,
		scriptName:   req.ScriptName,
		functionName: req.FunctionName,
		startedAt:    start,
		cancel:       cancel,
		done:         make(chan struct{}),
	}

	s.activeMu.Lock()
	s.activeExecutions[execID] = ae
	s.activeMu.Unlock()

	defer func() {
		s.activeMu.Lock()
		delete(s.activeExecutions, execID)
		s.activeMu.Unlock()
	}()

	// Announce the execution id first so clients (e.g. the admin TUI) can cancel
	// this streaming run via CancelExecution. The metadata field already exists
	// on ExecuteStreamResponse; clients that ignore it are unaffected.
	if err := stream.Send(&pb.ExecuteStreamResponse{
		Type:      pb.ExecuteStreamResponse_STREAM_TYPE_STATUS,
		Data:      "started",
		Timestamp: timestamppb.Now(),
		Metadata:  map[string]string{"execution_id": execID},
	}); err != nil {
		return err
	}

	go func() {
		defer close(ae.done)
		out, err := s.engine.Execute(ctx, source)
		result := &pb.ExecutionResult{
			Status:    pb.ExecutionStatus_EXECUTION_STATUS_COMPLETED,
			Output:    out,
			StartedAt: timestamppb.New(start),
		}
		if err != nil {
			result.Status = pb.ExecutionStatus_EXECUTION_STATUS_FAILED
			result.Error = err.Error()
		}
		ae.result = result
		close(lines)
		resCh <- runResult{out, err}
	}()

	for line := range lines {
		if err := stream.Send(&pb.ExecuteStreamResponse{
			Type:      pb.ExecuteStreamResponse_STREAM_TYPE_OUTPUT,
			Data:      line,
			Timestamp: timestamppb.Now(),
		}); err != nil {
			return err
		}
	}

	res := <-resCh
	result := &pb.ExecutionResult{
		StartedAt:     timestamppb.New(start),
		CompletedAt:   timestamppb.Now(),
		ExecutionTime: durationpb.New(time.Since(start)),
	}
	if res.err != nil {
		result.Status = pb.ExecutionStatus_EXECUTION_STATUS_FAILED
		result.Error = res.err.Error()
		s.log(remote.LevelError, fmt.Sprintf("stream failed (%s): %v", req.ScriptName, res.err))
	} else {
		result.Status = pb.ExecutionStatus_EXECUTION_STATUS_COMPLETED
		result.Output = res.output
		s.log(remote.LevelInfo, fmt.Sprintf("streamed (%s) in %s", req.ScriptName, time.Since(start)))
	}

	s.recordPolicyViolations(gctx, enf, pol, ctx, req)
	s.record(execID, req, result, start)

	return stream.Send(&pb.ExecuteStreamResponse{
		Type:        pb.ExecuteStreamResponse_STREAM_TYPE_COMPLETE,
		Timestamp:   timestamppb.Now(),
		FinalResult: result,
	})
}

// ExecuteBatch runs each request in sequence (the engine is a single VM) and
// aggregates the counts.
func (s *Server) ExecuteBatch(gctx context.Context, req *pb.ExecuteBatchRequest) (*pb.ExecuteBatchResponse, error) {
	start := time.Now()
	responses := make([]*pb.ExecuteResponse, 0, len(req.Requests))
	var successful, failed int32
	for _, r := range req.Requests {
		source, err := s.resolveSource(r.ScriptName, r.Source, "")
		if err != nil {
			execID := fmt.Sprintf("exec-%d", time.Now().UnixNano())
			resp := &pb.ExecuteResponse{
				ExecutionId: execID,
				Result: &pb.ExecutionResult{
					Status:      pb.ExecutionStatus_EXECUTION_STATUS_FAILED,
					Error:       err.Error(),
					StartedAt:   timestamppb.Now(),
					CompletedAt: timestamppb.Now(),
				},
			}
			responses = append(responses, resp)
			failed++
			continue
		}
		ctx, cancel, enf, pol, perr := s.prepareExecCtx(r)
		if perr != nil {
			resp := &pb.ExecuteResponse{
				ExecutionId: fmt.Sprintf("exec-%d", time.Now().UnixNano()),
				Result: &pb.ExecutionResult{
					Status:      pb.ExecutionStatus_EXECUTION_STATUS_FAILED,
					Error:       status.Convert(perr).Message(),
					StartedAt:   timestamppb.Now(),
					CompletedAt: timestamppb.Now(),
				},
			}
			responses = append(responses, resp)
			failed++
			continue
		}
		resp := s.executeOne(ctx, source, r)
		s.recordPolicyViolations(gctx, enf, pol, ctx, r)
		cancel()
		resp.ExecutionId = fmt.Sprintf("exec-%d", time.Now().UnixNano())
		responses = append(responses, resp)
		if resp.Result.Status == pb.ExecutionStatus_EXECUTION_STATUS_COMPLETED {
			successful++
		} else {
			failed++
		}
	}
	return &pb.ExecuteBatchResponse{
		Responses:  responses,
		Successful: successful,
		Failed:     failed,
		TotalTime:  durationpb.New(time.Since(start)),
	}, nil
}

func (s *Server) GetExecutionStatus(_ context.Context, req *pb.GetExecutionStatusRequest) (*pb.GetExecutionStatusResponse, error) {
	s.activeMu.Lock()
	ae, active := s.activeExecutions[req.ExecutionId]
	s.activeMu.Unlock()

	if active {
		elapsed := time.Since(ae.startedAt)
		return &pb.GetExecutionStatusResponse{
			ExecutionId:  ae.id,
			Status:       pb.ExecutionStatus_EXECUTION_STATUS_RUNNING,
			ElapsedTime:  durationpb.New(elapsed),
			StartedAt:    timestamppb.New(ae.startedAt),
			ScriptName:   ae.scriptName,
			FunctionName: ae.functionName,
		}, nil
	}

	s.execMu.Lock()
	defer s.execMu.Unlock()
	for _, r := range s.executions {
		if r.id == req.ExecutionId {
			return &pb.GetExecutionStatusResponse{
				ExecutionId:   r.id,
				Status:        r.status,
				ElapsedTime:   durationpb.New(r.duration),
				StartedAt:     timestamppb.New(r.startedAt),
				ScriptName:    r.scriptName,
				FunctionName:  r.functionName,
				OutputPreview: r.outputPreview,
			}, nil
		}
	}
	return nil, status.Errorf(codes.NotFound, "execution %q not found", req.ExecutionId)
}

// CancelExecution cancels a running execution. A graceful cancel calls the
// context cancel function so anything checking ctx.Done() can exit cleanly.
// A force cancel additionally replaces the Lua VM (Reset), re-registers
// modules, and reloads all stored scripts so the engine is usable again.
func (s *Server) CancelExecution(_ context.Context, req *pb.CancelExecutionRequest) (*pb.CancelExecutionResponse, error) {
	s.activeMu.Lock()
	ae, active := s.activeExecutions[req.ExecutionId]
	s.activeMu.Unlock()

	if !active {
		return &pb.CancelExecutionResponse{
			Success: false,
			Message: fmt.Sprintf("execution %q not found or already completed", req.ExecutionId),
		}, nil
	}

	ae.cancel()

	if req.Force {
		s.engine.Reset()
		s.engine.RegisterSystemModule()
		s.engine.RegisterIOModule()
		s.engine.RegisterNetworkModule()
		s.reloadAllScripts()
		s.log(remote.LevelWarn, fmt.Sprintf("force-cancelled execution %s, VM reset", req.ExecutionId))
		return &pb.CancelExecutionResponse{
			Success: true,
			Message: "execution force-cancelled, VM reset",
		}, nil
	}

	s.log(remote.LevelInfo, fmt.Sprintf("cancelled execution %s", req.ExecutionId))
	return &pb.CancelExecutionResponse{
		Success: true,
		Message: "execution cancelled",
	}, nil
}

func (s *Server) reloadAllScripts() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, sc := range s.scripts {
		if _, err := s.engine.Execute(context.Background(), sc.source); err != nil {
			s.log(remote.LevelWarn, fmt.Sprintf("failed to reload script %s after reset: %v", sc.name, err))
		} else {
			s.broadcastScriptUpdate(&pb.ScriptUpdateEvent{
				EventType:  pb.ScriptUpdateEvent_EVENT_TYPE_RELOADED,
				ScriptName: sc.name,
				ScriptInfo: sc.toProto(),
				Timestamp:  timestamppb.Now(),
			})
		}
	}
}
func (s *Server) ListExecutions(_ context.Context, req *pb.ListExecutionsRequest) (*pb.ListExecutionsResponse, error) {
	s.execMu.Lock()
	recs := make([]*executionRecord, len(s.executions))
	copy(recs, s.executions)
	s.execMu.Unlock()

	out := []*pb.ExecutionSummary{}
	for _, r := range recs {
		if req.ScriptName != "" && r.scriptName != req.ScriptName {
			continue
		}
		if req.Status != pb.ExecutionStatus_EXECUTION_STATUS_UNKNOWN && r.status != req.Status {
			continue
		}
		out = append(out, r.toSummary())
	}
	return &pb.ListExecutionsResponse{
		Executions: out,
		TotalCount: int32(len(out)),
	}, nil
}

func (s *Server) executeOne(ctx context.Context, source string, req *pb.ExecuteRequest) *pb.ExecuteResponse {
	start := time.Now()
	result := &pb.ExecutionResult{StartedAt: timestamppb.New(start)}

	for k, v := range req.Environment {
		s.engine.SetGlobal(k, v)
	}

	var output string
	var err error
	if req.FunctionName != "" {
		output, err = s.engine.CallFunction(ctx, source, req.FunctionName, req.Args)
	} else {
		output, err = s.engine.Execute(ctx, source)
	}

	result.ExecutionTime = durationpb.New(time.Since(start))
	result.CompletedAt = timestamppb.New(time.Now())
	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			result.Status = pb.ExecutionStatus_EXECUTION_STATUS_TIMEOUT
			result.Error = "execution timed out"
		} else if ctx.Err() != nil {
			result.Status = pb.ExecutionStatus_EXECUTION_STATUS_CANCELLED
			result.Error = "execution cancelled"
		} else {
			result.Status = pb.ExecutionStatus_EXECUTION_STATUS_FAILED
			result.Error = err.Error()
		}
		s.log(remote.LevelError, fmt.Sprintf("execute failed (%s): %v", req.ScriptName, err))
	} else {
		result.Status = pb.ExecutionStatus_EXECUTION_STATUS_COMPLETED
		result.Output = output
		s.log(remote.LevelInfo, fmt.Sprintf("executed (%s) in %s", req.ScriptName, result.ExecutionTime.AsDuration()))
	}

	return &pb.ExecuteResponse{Result: result}
}

// record stores an execution in the bounded history and updates aggregate
// counters. Must not be called while holding execMu.
func (s *Server) record(execID string, req *pb.ExecuteRequest, result *pb.ExecutionResult, started time.Time) {
	dur := time.Since(started)
	rec := &executionRecord{
		id:            execID,
		scriptName:    req.ScriptName,
		functionName:  req.FunctionName,
		status:        result.Status,
		startedAt:     started,
		duration:      dur,
		succeeded:     result.Status == pb.ExecutionStatus_EXECUTION_STATUS_COMPLETED,
		outputPreview: truncate(result.Output, previewLen),
	}

	s.execMu.Lock()
	defer s.execMu.Unlock()

	s.executions = append(s.executions, rec)
	if len(s.executions) > maxHistory {
		s.executions = s.executions[len(s.executions)-maxHistory:]
	}

	c := &s.execCounters
	c.total++
	c.totalDuration += dur
	if dur > c.maxDuration {
		c.maxDuration = dur
	}
	switch result.Status {
	case pb.ExecutionStatus_EXECUTION_STATUS_COMPLETED:
		c.successful++
	case pb.ExecutionStatus_EXECUTION_STATUS_FAILED:
		c.failed++
	case pb.ExecutionStatus_EXECUTION_STATUS_CANCELLED:
		c.cancelled++
	case pb.ExecutionStatus_EXECUTION_STATUS_TIMEOUT:
		c.timeout++
	}
	if rec.scriptName != "" {
		c.byScript[rec.scriptName]++
	}
}

func (r *executionRecord) toSummary() *pb.ExecutionSummary {
	return &pb.ExecutionSummary{
		ExecutionId: r.id,
		ScriptName:  r.scriptName,
		Status:      r.status,
		StartedAt:   timestamppb.New(r.startedAt),
		Duration:    durationpb.New(r.duration),
		Succeeded:   r.succeeded,
	}
}

// ============================================================================
// StatusService
// ============================================================================

func (s *Server) GetHealth(_ context.Context, _ *pb.HealthRequest) (*pb.HealthResponse, error) {
	return &pb.HealthResponse{
		Status:    pb.HealthStatus_HEALTH_STATUS_SERVING,
		Version:   serverVersion,
		Timestamp: timestamppb.Now(),
		Message:   "ok",
	}, nil
}

func (s *Server) GetVersion(_ context.Context, _ *emptypb.Empty) (*pb.VersionResponse, error) {
	return &pb.VersionResponse{
		Version:   serverVersion,
		GoVersion: runtime.Version(),
	}, nil
}

func (s *Server) ListClients(_ context.Context, req *pb.ListClientsRequest) (*pb.ListClientsResponse, error) {
	clients := s.clientTracker.ListClients(req.ConnectedOnly, req.Filter)
	pbClients := make([]*pb.ClientInfo, len(clients))
	for i, c := range clients {
		pbClients[i] = &pb.ClientInfo{
			Id:          c.ID,
			Address:     c.Address,
			UserAgent:   c.UserAgent,
			ConnectedAt: timestamppb.New(c.ConnectedAt),
			LastActive:  timestamppb.New(c.LastActive),
			IsConnected: c.IsConnected,
			Metadata:    c.Metadata,
		}
	}
	return &pb.ListClientsResponse{
		Clients:    pbClients,
		TotalCount: int32(len(pbClients)),
	}, nil
}

// snapshotCounters returns a read-only copy of the execution counters.
func (s *Server) snapshotCounters() execCounters {
	s.execMu.Lock()
	defer s.execMu.Unlock()
	by := make(map[string]int64, len(s.execCounters.byScript))
	for k, v := range s.execCounters.byScript {
		by[k] = v
	}
	return execCounters{
		total:         s.execCounters.total,
		successful:    s.execCounters.successful,
		failed:        s.execCounters.failed,
		cancelled:     s.execCounters.cancelled,
		timeout:       s.execCounters.timeout,
		totalDuration: s.execCounters.totalDuration,
		maxDuration:   s.execCounters.maxDuration,
		byScript:      by,
	}
}

func (s *Server) GetStats(_ context.Context, _ *pb.StatsRequest) (*pb.StatsResponse, error) {
	c := s.snapshotCounters()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)

	return &pb.StatsResponse{
		Server: &pb.ServerStats{
			Uptime:        timestamppb.New(s.startedAt), // proto types uptime as a timestamp
			TotalRequests: atomic.LoadInt64(&s.requests),
			ErrorCount:    c.failed,
			Goroutines:    int64(runtime.NumGoroutine()),
			MemoryUsedMb:  int64(m.Alloc / 1024 / 1024),
		},
		Vm: &pb.VMStats{
			PoolSize:          1, // single embedded VM
			Available:         1,
			TotalAcquisitions: c.total,
			TotalReleases:     c.total,
			StatsSince:        timestamppb.New(s.startedAt),
		},
		Executions: &pb.ExecutionStats{
			TotalExecutions: c.total,
			Successful:      c.successful,
			Failed:          c.failed,
			Cancelled:       c.cancelled,
			Timeout:         c.timeout,
			ScriptsExecuted: c.byScript,
		},
		WindowStart: timestamppb.New(s.startedAt),
		WindowEnd:   timestamppb.Now(),
	}, nil
}

func (s *Server) GetVMStats(_ context.Context, _ *pb.VMStatsRequest) (*pb.VMStatsResponse, error) {
	c := s.snapshotCounters()
	var avg time.Duration
	if c.total > 0 {
		avg = c.totalDuration / time.Duration(c.total)
	}
	return &pb.VMStatsResponse{
		PoolSize:          1,
		Available:         1,
		TotalAcquisitions: c.total,
		TotalReleases:     c.total,
		AvgExecutionTime:  durationpb.New(avg),
		MaxExecutionTime:  durationpb.New(c.maxDuration),
		StatsSince:        timestamppb.New(s.startedAt),
	}, nil
}

func (s *Server) GetExecutionStats(_ context.Context, _ *pb.ExecutionStatsRequest) (*pb.ExecutionStatsResponse, error) {
	c := s.snapshotCounters()

	s.execMu.Lock()
	durs := make([]time.Duration, 0, len(s.executions))
	for _, r := range s.executions {
		durs = append(durs, r.duration)
	}
	s.execMu.Unlock()

	var avg time.Duration
	if c.total > 0 {
		avg = c.totalDuration / time.Duration(c.total)
	}

	return &pb.ExecutionStatsResponse{
		TotalExecutions:  c.total,
		Successful:       c.successful,
		Failed:           c.failed,
		Cancelled:        c.cancelled,
		Timeout:          c.timeout,
		AvgExecutionTime: durationpb.New(avg),
		P50ExecutionTime: durationpb.New(percentile(durs, 0.50)),
		P95ExecutionTime: durationpb.New(percentile(durs, 0.95)),
		P99ExecutionTime: durationpb.New(percentile(durs, 0.99)),
		ScriptsExecuted:  c.byScript,
	}, nil
}

// ============================================================================
// helpers
// ============================================================================

// resolveSource picks the script source from an inline source, a file path, or
// a previously-loaded script name.
func (s *Server) resolveSource(name, src, path string) (string, error) {
	if src != "" {
		return src, nil
	}
	if path != "" {
		b, err := os.ReadFile(path)
		if err != nil {
			return "", status.Errorf(codes.InvalidArgument, "read script path: %v", err)
		}
		return string(b), nil
	}
	if name != "" {
		s.mu.RLock()
		sc, ok := s.scripts[name]
		s.mu.RUnlock()
		if !ok {
			return "", status.Errorf(codes.NotFound, "script %q not loaded", name)
		}
		return sc.source, nil
	}
	return "", status.Error(codes.InvalidArgument, "source, path, or script_name is required")
}

func (s *storedScript) toProto() *pb.ScriptInfo {
	return s.toProtoWithTags(nil)
}

func (s *storedScript) toProtoWithTags(tags map[string]string) *pb.ScriptInfo {
	ts := timestamppb.New(s.loaded)
	return &pb.ScriptInfo{
		Name: s.name,
		Metadata: &pb.ScriptMetadata{
			Name:      s.name,
			Hash:      s.hash,
			SizeBytes: int64(len(s.source)),
			CreatedAt: ts,
			UpdatedAt: ts,
			Tags:      tags,
		},
		Loaded:   true,
		LoadedAt: ts,
	}
}

func hashScript(source string) string {
	sum := sha256.Sum256([]byte(source))
	return hex.EncodeToString(sum[:])
}

// truncate returns s capped at n bytes.
func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

// percentile returns the p-quantile (0..1) of a duration slice without
// mutating the input. Returns 0 for an empty slice.
func percentile(durs []time.Duration, p float64) time.Duration {
	if len(durs) == 0 {
		return 0
	}
	s := append([]time.Duration(nil), durs...)
	sort.Slice(s, func(i, j int) bool { return s[i] < s[j] })
	idx := int(float64(len(s)-1) * p)
	if idx < 0 {
		idx = 0
	}
	if idx >= len(s) {
		idx = len(s) - 1
	}
	return s[idx]
}
