package v1

import (
	"testing"

	"gitlab.com/fueltracker/fueltracker/internal/api/gen"
)

func TestListLimit_clamps_generated_limit_to_api_range(t *testing.T) {
	// Given
	tooLarge := gen.Limit(101)
	withinRange := gen.Limit(100)

	// When / Then
	if got := listLimit(&tooLarge); got != 100 {
		t.Fatalf("large limit = %d, want 100", got)
	}
	if got := listLimit(&withinRange); got != 100 {
		t.Fatalf("accepted limit = %d, want 100", got)
	}
}
