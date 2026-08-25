package telemetry

import (
	"net/http"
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
