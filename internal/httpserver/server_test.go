package httpserver

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gitlab.com/fueltracker/fueltracker/internal/clock"
)

func Test_Server_returns_liveness_and_request_ID_when_running(t *testing.T) {
	// Given
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Listen() error = %v", err)
	}
	t.Cleanup(func() {
		if closeErr := listener.Close(); closeErr != nil && !errors.Is(closeErr, net.ErrClosed) {
			t.Errorf("listener.Close() error = %v", closeErr)
		}
	})
	server := New(testConfig(), Dependencies{
		Clock:  clock.System{},
		IDs:    fixedIDs{},
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}, Routes())
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	errs := make(chan error, 1)
	go func() { errs <- server.Serve(ctx, listener) }()

	// When
	response, err := http.Get("http://" + listener.Addr().String() + "/health/live")
	if err != nil {
		t.Fatalf("GET /health/live error = %v", err)
	}
	if response == nil {
		t.Fatal("GET /health/live response = nil")
	}
	t.Cleanup(func() {
		if closeErr := response.Body.Close(); closeErr != nil {
			t.Errorf("response.Body.Close() error = %v", closeErr)
		}
	})

	// Then
	if response.StatusCode != http.StatusOK {
		t.Errorf("status = %d, want %d", response.StatusCode, http.StatusOK)
	}
	if response.Header.Get("X-Request-ID") != "request-id" {
		t.Errorf("X-Request-ID = %q, want %q", response.Header.Get("X-Request-ID"), "request-id")
	}
	cancel()
	select {
	case serveErr := <-errs:
		if serveErr != nil {
			t.Errorf("Serve() error = %v", serveErr)
		}
	case <-time.After(time.Second):
		t.Error("Serve() did not exit after cancellation")
	}
}

func Test_Routes_serves_embedded_frontend_at_root(t *testing.T) {
	// Given
	request := httptest.NewRequest(http.MethodGet, "/", nil)
	recorder := httptest.NewRecorder()

	// When
	Routes().ServeHTTP(recorder, request)

	// Then
	if recorder.Code != http.StatusOK {
		t.Fatalf("GET / status = %d, want %d", recorder.Code, http.StatusOK)
	}
	if !strings.Contains(recorder.Body.String(), "Fueltracker") {
		t.Error("GET / body does not contain the embedded showcase")
	}
}

func Test_RoutesWithAPI_mounts_api_prefix_before_frontend(t *testing.T) {
	// Given
	apiHandler := http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.WriteHeader(http.StatusTeapot)
	})
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/api/v1/me", nil)

	// When
	RoutesWithAPI(apiHandler).ServeHTTP(recorder, request)

	// Then
	if recorder.Code != http.StatusTeapot {
		t.Fatalf("API route status = %d, want %d", recorder.Code, http.StatusTeapot)
	}
}

func Test_Server_returns_safe_error_when_handler_panics(t *testing.T) {
	// Given
	server := New(testConfig(), Dependencies{
		Clock:  clock.System{},
		IDs:    fixedIDs{},
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}, http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("private value") }))
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/", nil)

	// When
	server.Handler().ServeHTTP(recorder, request)

	// Then
	if recorder.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want %d", recorder.Code, http.StatusInternalServerError)
	}
	if recorder.Body.String() != "{\"error\":\"internal_server_error\"}\n" {
		t.Errorf("body = %q, want safe error body", recorder.Body.String())
	}
}

func Test_New_applies_configured_timeouts(t *testing.T) {
	// Given
	configuration := testConfig()
	dependencies := Dependencies{
		Clock:  clock.System{},
		IDs:    fixedIDs{},
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}

	// When
	server := New(configuration, dependencies, Routes())

	// Then
	if server.httpServer.ReadHeaderTimeout != configuration.ReadHeaderTimeout ||
		server.httpServer.ReadTimeout != configuration.ReadTimeout ||
		server.httpServer.WriteTimeout != configuration.WriteTimeout ||
		server.httpServer.IdleTimeout != configuration.IdleTimeout {
		t.Errorf("HTTP server timeouts = %+v, want %+v", server.httpServer, configuration)
	}
}

func Test_Routes_readiness_reports_dependency_state(t *testing.T) {
	// Given
	serverUnavailable := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/health/ready", nil)

	// When
	Routes(func(context.Context) error { return errors.New("database unavailable") }).ServeHTTP(serverUnavailable, request)

	// Then
	if serverUnavailable.Code != http.StatusServiceUnavailable {
		t.Errorf("unready status = %d, want %d", serverUnavailable.Code, http.StatusServiceUnavailable)
	}

	// Given
	serverReady := httptest.NewRecorder()
	// When
	Routes(func(context.Context) error { return nil }).ServeHTTP(serverReady, request)
	// Then
	if serverReady.Code != http.StatusOK {
		t.Errorf("ready status = %d, want %d", serverReady.Code, http.StatusOK)
	}
}

func Test_Server_logs_traceparent_trace_id_when_request_completes(t *testing.T) {
	// Given
	var logs bytes.Buffer
	server := New(testConfig(), Dependencies{
		Clock:  clock.System{},
		IDs:    fixedIDs{},
		Logger: slog.New(slog.NewJSONHandler(&logs, nil)),
	}, http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.WriteHeader(http.StatusNoContent)
	}))
	request := httptest.NewRequest(http.MethodGet, "/trace-test", nil)
	request.Header.Set("traceparent", "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01")
	recorder := httptest.NewRecorder()

	// When
	server.Handler().ServeHTTP(recorder, request)

	// Then
	if recorder.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusNoContent)
	}
	if !strings.Contains(logs.String(), `"trace_id":"4bf92f3577b34da6a3ce929d0e0e4736"`) {
		t.Fatalf("logs = %q, missing supplied trace ID", logs.String())
	}
}

func testConfig() Config {
	return Config{
		Address:           "127.0.0.1:0",
		ReadHeaderTimeout: time.Second,
		ReadTimeout:       time.Second,
		WriteTimeout:      time.Second,
		IdleTimeout:       time.Second,
		ShutdownTimeout:   time.Second,
	}
}

type fixedIDs struct{}

func (fixedIDs) NewID() (string, error) {
	return "request-id", nil
}
