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
		Logger: slog.New(slog.DiscardHandler),
	}, RoutesWithAPIAndWeb(nil, nil))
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
	RoutesWithAPIAndWeb(nil, nil).ServeHTTP(recorder, request)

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
	RoutesWithAPIAndWeb(apiHandler, nil).ServeHTTP(recorder, request)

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
		Logger: slog.New(slog.DiscardHandler),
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
		Logger: slog.New(slog.DiscardHandler),
	}

	// When
	server := New(configuration, dependencies, RoutesWithAPIAndWeb(nil, nil))

	// Then
	if server.httpServer.ReadHeaderTimeout != configuration.ReadHeaderTimeout ||
		server.httpServer.ReadTimeout != configuration.ReadTimeout ||
		server.httpServer.WriteTimeout != configuration.WriteTimeout ||
		server.httpServer.IdleTimeout != configuration.IdleTimeout || server.shutdownTimeout != configuration.ShutdownTimeout {
		t.Errorf("HTTP server timeouts = %+v, want %+v", server.httpServer, configuration)
	}
}

func Test_Routes_readiness_reports_dependency_state(t *testing.T) {
	// Given
	serverUnavailable := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/health/ready", nil)

	// When
	RoutesWithAPIAndWeb(nil, nil, func(context.Context) error { return errors.New("database unavailable") }).ServeHTTP(serverUnavailable, request)

	// Then
	if serverUnavailable.Code != http.StatusServiceUnavailable {
		t.Errorf("unready status = %d, want %d", serverUnavailable.Code, http.StatusServiceUnavailable)
	}

	// Given
	serverReady := httptest.NewRecorder()
	// When
	RoutesWithAPIAndWeb(nil, nil, func(context.Context) error { return nil }).ServeHTTP(serverReady, request)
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
		ReadTimeout:       2 * time.Second,
		WriteTimeout:      3 * time.Second,
		IdleTimeout:       4 * time.Second,
		ShutdownTimeout:   5 * time.Second,
	}
}

type fixedIDs struct{}

func (fixedIDs) NewID() (string, error) {
	return "request-id", nil
}

func TestReadinessRunsEachProbeAndDefaultsToReady(t *testing.T) {
	ready := httptest.NewRecorder()
	RoutesWithAPIAndWeb(nil, nil).ServeHTTP(ready, httptest.NewRequest("GET", "/health/ready", nil))
	if ready.Code != 200 || ready.Header().Get("Content-Type") != "application/json" || ready.Body.String() != "{\"status\":\"ready\"}\n" {
		t.Fatalf("default readiness %d %s", ready.Code, ready.Body)
	}
	failed := httptest.NewRecorder()
	RoutesWithAPIAndWeb(nil, nil, nil, func(context.Context) error { return nil }, func(context.Context) error { return errors.New("offline") }, func(context.Context) error { t.Fatal("ran after failure"); return nil }).ServeHTTP(failed, httptest.NewRequest("GET", "/health/ready", nil))
	if failed.Code != 503 || !strings.Contains(failed.Body.String(), "unavailable") {
		t.Fatalf("failed probe %d %s", failed.Code, failed.Body)
	}
}

func TestEmptySuccessAndResponseController(t *testing.T) {
	var logs bytes.Buffer
	server := New(testConfig(), Dependencies{Clock: clock.System{}, IDs: fixedIDs{}, Logger: slog.New(slog.NewJSONHandler(&logs, nil))}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/flush" {
			if err := http.NewResponseController(w).Flush(); err != nil {
				t.Error(err)
			}
		}
	}))
	for _, path := range []string{"/empty", "/flush"} {
		server.Handler().ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", path, nil))
	}
	if strings.Count(logs.String(), `"status":200`) != 2 {
		t.Fatalf("incorrect status %s", logs.String())
	}
}

func TestCSVRequestLimitIsRouteSpecific(t *testing.T) {
	cfg := testConfig()
	cfg.MaxBodyBytes = 1 << 20
	server := New(cfg, Dependencies{Clock: clock.System{}, IDs: fixedIDs{}, Logger: slog.New(slog.DiscardHandler)}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := io.Copy(io.Discard, r.Body); err != nil {
			w.WriteHeader(413)
			return
		}
		w.WriteHeader(204)
	}))
	path := "/vehicles/00000000-0000-0000-0000-000000000001/data"
	for _, tc := range []struct {
		path       string
		size, want int
	}{{path, 10<<20 + 512, 204}, {path, 11 << 20, 413}, {"/login", 1<<20 + 1, 413}, {path + "/extra", 1<<20 + 1, 413}, {"/api/v1/data", 1<<20 + 1, 413}} {
		for _, chunked := range []bool{false, true} {
			req := httptest.NewRequest("POST", tc.path, strings.NewReader(strings.Repeat("x", tc.size)))
			req.Header.Set("Content-Type", "multipart/form-data; boundary=test")
			if chunked {
				req.ContentLength = -1
			}
			rec := httptest.NewRecorder()
			server.Handler().ServeHTTP(rec, req)
			if rec.Code != tc.want {
				t.Errorf("%+v chunked %t = %d", tc, chunked, rec.Code)
			}
		}
	}
}
