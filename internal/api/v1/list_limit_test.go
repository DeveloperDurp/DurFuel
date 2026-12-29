package v1

import (
	"testing"

	"gitlab.com/fueltracker/fueltracker/internal/api/gen"
)

func TestListLimit_clamps_generated_limit_to_api_range(t *testing.T) {
	if got := listLimit(nil); got != 50 {
		t.Fatalf("default limit = %d, want 50", got)
	}
	for input, want := range map[gen.Limit]int32{-5: 1, 0: 1, 1: 1, 25: 25, 100: 100, 101: 100} {
		if got := listLimit(&input); got != want {
			t.Errorf("limit %d = %d, want %d", input, got, want)
		}
	}
}
