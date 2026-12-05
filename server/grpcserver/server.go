// Package grpcserver provides a gRPC server with graceful shutdown and health
// reporting.
//
// Create a [Server] with [New], register services on it and run it with
// [graceful.StartGRPCServer], which stops it when the context is cancelled:
//
//	srv := grpcserver.New(grpcserver.WithHealthCheck(), grpcserver.WithReflection())
//	pb.RegisterFooServer(srv, fooImpl)
//
//	lis, err := net.Listen("tcp", ":50051")
//	if err != nil {
//		return err
//	}
//	return graceful.StartGRPCServer(ctx, lis, srv)
package grpcserver

import (
	"net"

	"google.golang.org/grpc"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/reflection"
)

// Server wraps a gRPC server and, optionally, a health service that reports
// SERVING while the server is running. Register services on [Server] itself,
// e.g. pb.RegisterFooServer(s, impl), so the health service tracks them.
// Services registered directly on the embedded [grpc.Server] are not tracked.
//
// A [Server] can only be served once; it cannot be reused after it is stopped.
type Server struct {
	*grpc.Server
	health *health.Server
}

// RegisterService registers a service on the wrapped server. If health checks
// are enabled, the service reports NOT_SERVING until [Server.Serve] is called.
// Like [grpc.Server.RegisterService], it must be called before
// [Server.Serve].
func (s *Server) RegisterService(desc *grpc.ServiceDesc, impl any) {
	s.Server.RegisterService(desc, impl)
	if s.health != nil {
		s.health.SetServingStatus(desc.ServiceName, healthpb.HealthCheckResponse_NOT_SERVING)
	}
}

// Serve serves on lis using the wrapped server. If health checks are enabled,
// it first sets the server and all registered services to SERVING. It blocks
// until the server is stopped. Prefer
// [github.com/flohansen/microdoze/graceful.StartGRPCServer], which also stops
// the server on shutdown.
func (s *Server) Serve(lis net.Listener) error {
	if s.health != nil {
		s.health.Resume()
	}
	return s.Server.Serve(lis)
}

// GracefulStop gracefully stops the wrapped server. If health checks are
// enabled, it first sets all services to NOT_SERVING, so clients stop sending
// new requests. It blocks until all open RPCs have finished, including
// streams like health Watch calls that only end when the client closes them.
// Use [github.com/flohansen/microdoze/graceful.StartGRPCServer] with a
// shutdown timeout to bound the wait.
func (s *Server) GracefulStop() {
	if s.health != nil {
		s.health.Shutdown()
	}
	s.Server.GracefulStop()
}

// New creates a [Server] backed by a new [grpc.Server] configured with the
// options passed to [WithServerOptions]. The health and reflection services
// are registered if enabled. With health checks enabled, the server reports
// NOT_SERVING until [Server.Serve] is called.
func New(opts ...ServerOption) *Server {
	options := &serverOpts{}
	for _, opt := range opts {
		opt(options)
	}

	s := &Server{Server: grpc.NewServer(options.serverOpts...)}
	if options.useHealthCheck {
		s.health = health.NewServer()
		s.health.SetServingStatus("", healthpb.HealthCheckResponse_NOT_SERVING)
		healthpb.RegisterHealthServer(s, s.health)
	}
	if options.useReflection {
		reflection.Register(s)
	}

	return s
}

// serverOpts holds the configuration collected from [ServerOption] values.
type serverOpts struct {
	serverOpts     []grpc.ServerOption
	useReflection  bool
	useHealthCheck bool
}

// ServerOption configures a [Server].
type ServerOption func(s *serverOpts)

// WithServerOptions adds options passed to [grpc.NewServer], e.g.
// interceptors or credentials. Multiple calls accumulate.
func WithServerOptions(opts ...grpc.ServerOption) ServerOption {
	return func(s *serverOpts) {
		s.serverOpts = append(s.serverOpts, opts...)
	}
}

// WithReflection registers the gRPC server reflection service, which lets
// tools like grpcurl discover the server's services.
func WithReflection() ServerOption {
	return func(s *serverOpts) {
		s.useReflection = true
	}
}

// WithHealthCheck registers the standard gRPC health service. It reports
// SERVING for the server and every registered service while [Server.Serve]
// runs, and NOT_SERVING before it starts and once [Server.GracefulStop] is
// called.
func WithHealthCheck() ServerOption {
	return func(s *serverOpts) {
		s.useHealthCheck = true
	}
}
