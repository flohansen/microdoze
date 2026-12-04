// Package grpcserver provides a gRPC server with graceful shutdown and health
// reporting.
package grpcserver

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"time"

	"github.com/flohansen/microdoze/graceful"
	"google.golang.org/grpc"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/reflection"
)

// GRPCServer is the subset of *grpc.Server used by Server.
type GRPCServer interface {
	RegisterService(desc *grpc.ServiceDesc, impl any)
	Serve(lis net.Listener) error
	GetServiceInfo() map[string]grpc.ServiceInfo
	GracefulStop()
	Stop()
}

const (
	defaultListenAddr      = ":50051"
	defaultShutdownTimeout = 30 * time.Second
)

// Server wraps a gRPC server with graceful shutdown and, optionally, a
// health service that reports SERVING while the server is running.
type Server struct {
	GRPCServer
	listenAddr      string
	shutdownTimeout time.Duration
	health          *health.Server
}

// GracefulStop sets all services to NOT_SERVING, so clients stop sending new
// requests, and then gracefully stops the wrapped server. Prefer ServeGraceful
// over calling it directly.
func (s *Server) GracefulStop() {
	if s.health != nil {
		s.health.Shutdown()
	}
	s.GRPCServer.GracefulStop()
}

// Serve sets all registered services to SERVING and serves on lis using the
// wrapped server. Prefer ServeGraceful, which also stops the server on
// shutdown.
func (s *Server) Serve(lis net.Listener) error {
	s.updateServiceHealth(healthpb.HealthCheckResponse_SERVING)
	return s.GRPCServer.Serve(lis)
}

// updateServiceHealth sets the status of all registered services and of the
// overall server (""). It does nothing if health checks are disabled.
func (s *Server) updateServiceHealth(status healthpb.HealthCheckResponse_ServingStatus) {
	if s.health != nil {
		for service := range s.GetServiceInfo() {
			s.health.SetServingStatus(service, status)
		}
		s.health.SetServingStatus("", status)
	}
}

// New wraps the given server, typically a *grpc.Server. It listens on
// :50051 and waits up to 30s for a graceful shutdown unless configured
// otherwise. The health and reflection services are registered on the server
// if enabled. Register application services before calling New so the
// health service reports a status for them from the start.
func New(server GRPCServer, opts ...Option) *Server {
	serverOpts := &options{
		listenAddr:      defaultListenAddr,
		shutdownTimeout: defaultShutdownTimeout,
	}
	for _, opt := range opts {
		opt(serverOpts)
	}

	s := &Server{
		GRPCServer:      server,
		listenAddr:      serverOpts.listenAddr,
		shutdownTimeout: serverOpts.shutdownTimeout,
	}
	if serverOpts.healthCheck {
		s.health = health.NewServer()
		healthpb.RegisterHealthServer(s, s.health)
	}
	if serverOpts.reflection {
		reflection.Register(s)
	}

	s.updateServiceHealth(healthpb.HealthCheckResponse_NOT_SERVING)
	return s
}

// ServeGraceful listens on the configured address and serves until ctx is
// cancelled or serving fails. Either way the server is stopped before
// returning: health is set to NOT_SERVING, open RPCs are drained, and
// remaining connections are closed once the shutdown timeout expires.
// It returns nil after a shutdown triggered by ctx, and the serve error
// otherwise. The underlying gRPC server cannot be reused afterwards.
func (s *Server) ServeGraceful(ctx context.Context) error {
	lis, err := net.Listen("tcp", s.listenAddr)
	if err != nil {
		return fmt.Errorf("net listen: %w", err)
	}
	defer lis.Close()

	slog.Info("starting grpc server", "addr", lis.Addr().String())
	defer slog.Info("grpc server shutdown complete")
	return graceful.StartGRPCServer(ctx, lis, s, graceful.WithShutdownTimeout(s.shutdownTimeout))
}

type options struct {
	listenAddr      string
	shutdownTimeout time.Duration
	reflection      bool
	healthCheck     bool
}

// Option configures a Server.
type Option func(s *options)

// WithListenAddress sets the TCP address to listen on, e.g. ":8080". Use ":0"
// to pick a random free port.
func WithListenAddress(addr string) Option {
	return func(s *options) {
		s.listenAddr = addr
	}
}

// WithShutdownTimeout sets how long to wait for open RPCs to finish before
// forcibly closing all connections. A timeout of zero or less stops the
// server immediately. On Kubernetes, keep it below
// terminationGracePeriodSeconds.
func WithShutdownTimeout(timeout time.Duration) Option {
	return func(s *options) {
		s.shutdownTimeout = timeout
	}
}

// WithReflection registers the gRPC server reflection service, which lets
// tools like grpcurl discover the server's services.
func WithReflection() Option {
	return func(s *options) {
		s.reflection = true
	}
}

// WithHealthCheck registers the standard gRPC health service. It reports
// SERVING for the server and every registered service while ServeGraceful
// runs, and NOT_SERVING before it starts and once shutdown begins.
func WithHealthCheck() Option {
	return func(s *options) {
		s.healthCheck = true
	}
}
