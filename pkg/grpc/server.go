package grpc

import (
	"go.uber.org/zap"
)

type Server struct {
	logger *zap.Logger
}

func NewServer(cfg interface{}, logger *zap.Logger) (*Server, error) {
	return &Server{
		logger: logger,
	}, nil
}

func (s *Server) Start() error {
	s.logger.Info("gRPC server starting - to be implemented")
	return nil
}

func (s *Server) Stop() {
	s.logger.Info("gRPC server stopping")
}

func (s *Server) Address() string {
	return ":50051"
}
