package fuelcalc

import (
	"testing"

	"github.com/stretchr/testify/require"
	"pgregory.net/rapid"

	"gitlab.com/fueltracker/fueltracker/internal/domain"
)

func TestRecompute_missedChainsNeverYieldEconomyBeforeNewBaseline(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		// Given
		partialCount := rapid.IntRange(0, 5).Draw(t, "partial_count")
		vehicle, err := domain.NewVehicleID(domain.RawID("property-car"))
		require.NoError(t, err)
		events := []Event{
			event(t, vehicle, "baseline", "2026-01-01", 100, 0, 0, domain.FullFill{}),
			event(t, vehicle, "valid-before-miss", "2026-01-02", 110, 10, 10, domain.FullFill{}),
			missedEvent(t, vehicle, "missed", "2026-01-03"),
		}
		for index := range partialCount {
			events = append(events, event(t, vehicle, "partial-"+formatIndex(index), "2026-01-04", 0, 1, 1, domain.PartialFill{}))
		}
		events = append(events,
			event(t, vehicle, "new-baseline", "2026-01-05", 120, 10, 10, domain.FullFill{}),
			event(t, vehicle, "new-valid", "2026-01-06", 130, 10, 10, domain.FullFill{}),
		)

		// When
		result, err := Recompute(events, Config{Mode: Odometer})

		// Then
		require.NoError(t, err)
		missedIndex := 2
		baselineIndex := missedIndex + partialCount + 1
		for index := missedIndex; index <= baselineIndex; index++ {
			require.False(t, result.Intervals[index].Gap.Valid())
			require.True(t, result.Intervals[index].Economy.IsZero())
		}
		require.True(t, result.Intervals[baselineIndex+1].Gap.Valid())
		require.Equal(t, "1", result.Intervals[baselineIndex+1].Economy.String())
	})
}

func formatIndex(index int) string { return string(rune('0' + index)) }
