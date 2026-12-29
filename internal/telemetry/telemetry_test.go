package telemetry

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestRegistry_Observe_ignores_negative_duration(t *testing.T) {
	// Given
	registry := New(nil)

	// When
	registry.Observe(http.StatusOK, -time.Millisecond)

	// Then
	if registry.seconds.Load() != 0 {
		t.Fatalf("duration total = %d, want 0", registry.seconds.Load())
	}
}

func TestMetricsWithoutPoolAndInvalidTrace(t *testing.T) {
	r := New(nil)
	r.Observe(500, time.Second)
	rec := httptest.NewRecorder()
	request := httptest.NewRequest("GET", "/metrics", nil)
	r.Handler(rec, request)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "fueltracker_http_errors_total 1\n") || strings.Contains(rec.Body.String(), "db_pool") {
		t.Fatalf("unexpected metrics %s", rec.Body)
	}
	request.Header.Set("traceparent", "00-4bf92f3577b34da6a3ce929d0e0e4736-0000000000000000-01")
	if got := TraceIDFromContext(WithTraceID(t.Context(), request)); got != "" {
		t.Errorf("invalid parent produced %s", got)
	}
}
