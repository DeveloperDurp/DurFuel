// Package httpserver provides the application HTTP boundary and lifecycle.
package httpserver

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"sync/atomic"
	"time"

	"gitlab.com/fueltracker/fueltracker/internal/account"
	"gitlab.com/fueltracker/fueltracker/internal/clock"
	"gitlab.com/fueltracker/fueltracker/internal/telemetry"
)

// Config contains the HTTP server settings supplied by the configuration boundary.
type Config struct {
	Address           string
	TrustedHost       string
	TrustedOrigin     string
	MaxBodyBytes      int64
	Production        bool
	ReadHeaderTimeout time.Duration
	ReadTimeout       time.Duration
	WriteTimeout      time.Duration
	IdleTimeout       time.Duration
	ShutdownTimeout   time.Duration
}

// IDGenerator creates request identifiers.
type IDGenerator interface {
	NewID() (string, error)
}

// RandomIDs creates cryptographically random request identifiers.
type RandomIDs struct{}

// NewID returns a random hexadecimal request identifier.
func (RandomIDs) NewID() (string, error) {
	bytes := make([]byte, 16)
	if _, err := rand.Read(bytes); err != nil {
		return "", fmt.Errorf("read random request ID: %w", err)
	}
	return hex.EncodeToString(bytes), nil
}

// Dependencies are injected process dependencies used by HTTP middleware.
type Dependencies struct {
	Account *account.Service
	Clock   clock.Clock
	IDs     IDGenerator
	Logger  *slog.Logger
	Metrics *telemetry.Registry
	Drain   *DrainState
}

type DrainState struct{ draining atomic.Bool }

func (d *DrainState) Begin() { d.draining.Store(true) }
func (d *DrainState) Ready() error {
	if d.draining.Load() {
		return errors.New("server draining")
	}
	return nil
}

// Server owns a configured HTTP server and its graceful lifecycle.
type Server struct {
	httpServer      *http.Server
	drain           *DrainState
	shutdownTimeout time.Duration
}

// New builds an HTTP server around the supplied application routes.
func New(configuration Config, dependencies Dependencies, routes http.Handler) *Server {
	handler := requestIDs(dependencies.IDs, requestLogger(
		dependencies.Logger,
		dependencies.Clock,
		dependencies.Metrics,
		recovery(dependencies.Logger, securityBoundary(configuration, routes)),
	))

	return &Server{
		httpServer: &http.Server{
			Addr:              configuration.Address,
			Handler:           handler,
			ReadHeaderTimeout: configuration.ReadHeaderTimeout,
			ReadTimeout:       configuration.ReadTimeout,
			WriteTimeout:      configuration.WriteTimeout,
			IdleTimeout:       configuration.IdleTimeout,
		},
		shutdownTimeout: configuration.ShutdownTimeout,
		drain:           dependencies.Drain,
	}
}

// Routes returns the routes available before application features are wired.
func Routes(readiness ...func(context.Context) error) http.Handler {
	return RoutesWithAPI(nil, readiness...)
}

// RoutesWithAPI mounts the API before the frontend catch-all route.
func RoutesWithAPI(apiHandler http.Handler, readiness ...func(context.Context) error) http.Handler {
	return RoutesWithAPIAndWeb(apiHandler, nil, readiness...)
}

// Handler exposes the protected handler for in-process tests and embeddings.
func (s *Server) Handler() http.Handler {
	return s.httpServer.Handler
}

// Run listens on the configured address and serves until cancellation or failure.
func (s *Server) Run(ctx context.Context) error {
	listener, err := net.Listen("tcp", s.httpServer.Addr)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", s.httpServer.Addr, err)
	}
	return s.Serve(ctx, listener)
}

// Serve serves a supplied listener and performs graceful shutdown on cancellation.
func (s *Server) Serve(ctx context.Context, listener net.Listener) error {
	errs := make(chan error, 1)
	go func() { errs <- s.httpServer.Serve(listener) }()

	select {
	case err := <-errs:
		return serveError(err)
	case <-ctx.Done():
		if dependencies := s.drain; dependencies != nil {
			dependencies.Begin()
		}
		shutdownContext, cancel := context.WithTimeout(context.WithoutCancel(ctx), s.shutdownTimeout)
		defer cancel()
		if err := s.httpServer.Shutdown(shutdownContext); err != nil {
			return fmt.Errorf("shutdown HTTP server: %w", err)
		}
		return serveError(<-errs)
	}
}

func serveError(err error) error {
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return fmt.Errorf("serve HTTP server: %w", err)
}

func liveness(writer http.ResponseWriter, _ *http.Request) {
	writer.Header().Set("Content-Type", "application/json")
	writer.WriteHeader(http.StatusOK)
	if _, err := io.WriteString(writer, "{\"status\":\"ok\"}\n"); err != nil {
		return
	}
}
