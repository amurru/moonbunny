// Package grpc implements moonbunny's gRPC server. It hosts the ScriptService,
// ExecutionService, and StatusService defined in proto/moonbunny.proto, backed
// by an embedded Lua engine. The remaining generated services
// (ToolRegistryService, PolicyService) are intentionally not registered yet.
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
	"strings"
	"sync"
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
	"shodow/moonbunny/pkg/remote"
	pb "shodow/moonbunny/proto"
)

// serverVersion is reported via StatusService.GetVersion. It mirrors the
// binaryVersion in cmd/moonbunny/main.go.
const serverVersion = "0.1.0"

// Server hosts the moonbunny gRPC services over a single embedded Lua VM.
type Server struct {
	pb.UnimplementedScriptServiceServer
	pb.UnimplementedExecutionServiceServer
	pb.UnimplementedStatusServiceServer

	cfg    *config.Config
	engine *lua.Engine
	logger *remote.RemoteLogger

	ln      net.Listener
	srv     *grpc.Server
	mu      sync.RWMutex
	scripts map[string]*storedScript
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

// storedScript is the registry entry for a loaded script.
type storedScript struct {
	name   string
	source string
	hash   string
	loaded time.Time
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

	return &Server{
		cfg:     cfg,
		engine:  engine,
		scripts: make(map[string]*storedScript),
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

	opts := []grpc.ServerOption{}
	if creds, err := s.transportCredentials(); err != nil {
		return err
	} else if creds != nil {
		opts = append(opts, grpc.Creds(creds))
	}
	s.srv = grpc.NewServer(opts...)

	pb.RegisterScriptServiceServer(s.srv, s)
	pb.RegisterExecutionServiceServer(s.srv, s)
	pb.RegisterStatusServiceServer(s.srv, s)

	fmt.Printf("gRPC server listening on %s\n", addr)
	s.log(remote.LevelInfo, fmt.Sprintf("gRPC server listening on %s", addr))
	go s.srv.Serve(ln)
	return nil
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

	// Load (run once) so the script's globals/functions are defined in the VM.
	if _, err := s.engine.Execute(source); err != nil {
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
	s.mu.Unlock()
	if !ok {
		return nil, status.Errorf(codes.NotFound, "script %q not found", req.Name)
	}
	// Note: definitions already in the shared VM are not torn down; unloading
	// only removes the script from the registry.
	return &pb.UnloadScriptResponse{Success: true, Message: "unloaded"}, nil
}

func (s *Server) ReloadScript(_ context.Context, req *pb.ReloadScriptRequest) (*pb.ReloadScriptResponse, error) {
	s.mu.Lock()
	sc, ok := s.scripts[req.Name]
	s.mu.Unlock()
	if !ok {
		return nil, status.Errorf(codes.NotFound, "script %q not found", req.Name)
	}
	if _, err := s.engine.Execute(sc.source); err != nil {
		return &pb.ReloadScriptResponse{
			Success: false,
			Message: fmt.Sprintf("reload failed: %v", err),
		}, nil
	}
	sc.loaded = time.Now()
	return &pb.ReloadScriptResponse{Script: sc.toProto(), Success: true, Message: "reloaded"}, nil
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
// ExecutionService
// ============================================================================

func (s *Server) Execute(_ context.Context, req *pb.ExecuteRequest) (*pb.ExecuteResponse, error) {
	source, err := s.resolveSource(req.ScriptName, req.Source, "")
	if err != nil {
		return nil, err
	}

	// Expose environment entries as Lua globals accessible from the script.
	for k, v := range req.Environment {
		s.engine.SetGlobal(k, v)
	}

	start := time.Now()
	var output string
	if req.FunctionName != "" {
		output, err = s.engine.CallFunction(source, req.FunctionName, req.Args)
	} else {
		output, err = s.engine.Execute(source)
	}
	elapsed := time.Since(start)

	result := &pb.ExecutionResult{
		StartedAt:     timestamppb.New(start),
		CompletedAt:   timestamppb.New(time.Now()),
		ExecutionTime: durationpb.New(elapsed),
	}
	if err != nil {
		result.Status = pb.ExecutionStatus_EXECUTION_STATUS_FAILED
		result.Error = err.Error()
		s.log(remote.LevelError, fmt.Sprintf("execute failed (%s): %v", req.ScriptName, err))
	} else {
		result.Status = pb.ExecutionStatus_EXECUTION_STATUS_COMPLETED
		result.Output = output
		s.log(remote.LevelInfo, fmt.Sprintf("executed (%s) in %s", req.ScriptName, elapsed))
	}

	return &pb.ExecuteResponse{
		ExecutionId: fmt.Sprintf("exec-%d", start.UnixNano()),
		Result:      result,
	}, nil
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
