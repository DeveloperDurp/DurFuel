package fuelcalc

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"gitlab.com/fueltracker/fueltracker/internal/domain"
)

func TestRecompute_editRecomputesFollowingIntervalsAndSeries(t *testing.T) {
	// Given
	vehicle, err := domain.NewVehicleID(domain.RawID("edit-car"))
	require.NoError(t, err)
	history := mutationHistory(t, vehicle)
	originalSecond := history[1]
	config := Config{Mode: Odometer, RollingWindow: 100 * 24 * time.Hour, Period: 100 * 24 * time.Hour}

	// When
	edited := append([]Event(nil), history...)
	edited[1] = event(t, vehicle, "second", "2026-01-02", 105, 5, 5, domain.FullFill{})
	result, err := Recompute(edited, config)

	// Then
	require.NoError(t, err)
	require.Equal(t, "5", result.Intervals[1].Distance.String())
	require.Equal(t, "5", result.Intervals[1].Volume.String())
	require.Equal(t, "15", result.Intervals[2].Distance.String())
	require.Equal(t, "10", result.Intervals[2].Volume.String())
	require.Equal(t, "30", result.Totals.Distance.String())
	require.Equal(t, "25", result.Totals.Volume.String())
	require.Equal(t, "1.2", result.Totals.Economy.String())
	require.Equal(t, "1.2", result.Rolling[3].Economy.String())
	require.Equal(t, "1.2", result.Periods[0].Economy.String())
	require.Equal(t, originalSecond.Odometer.String(), history[1].Odometer.String())
	require.Equal(t, "second", history[1].ID.String())
}

func TestRecompute_deleteRecomputesAffectedIntervalsAndAggregates(t *testing.T) {
	// Given
	vehicle, err := domain.NewVehicleID(domain.RawID("delete-car"))
	require.NoError(t, err)
	history := mutationHistory(t, vehicle)
	originalIDs := []string{history[0].ID.String(), history[1].ID.String(), history[2].ID.String(), history[3].ID.String()}
	config := Config{Mode: Odometer, RollingWindow: 100 * 24 * time.Hour, Period: 100 * 24 * time.Hour}

	// When
	deleted := append([]Event(nil), history[:1]...)
	deleted = append(deleted, history[2:]...)
	result, err := Recompute(deleted, config)

	// Then
	require.NoError(t, err)
	require.Equal(t, "20", result.Intervals[1].Distance.String())
	require.Equal(t, "10", result.Intervals[1].Volume.String())
	require.Equal(t, "30", result.Totals.Distance.String())
	require.Equal(t, "20", result.Totals.Volume.String())
	require.Equal(t, "1.5", result.Totals.Economy.String())
	require.Equal(t, "1.5", result.Rolling[2].Economy.String())
	require.Equal(t, "1.5", result.Periods[0].Economy.String())
	require.Equal(t, []string{history[0].ID.String(), history[1].ID.String(), history[2].ID.String(), history[3].ID.String()}, originalIDs)
	require.Equal(t, "third", result.Intervals[1].EndingID.String())
}

func mutationHistory(t *testing.T, vehicle domain.VehicleID) []Event {
	t.Helper()
	return []Event{
		event(t, vehicle, "first", "2026-01-01", 100, 0, 0, domain.FullFill{}),
		event(t, vehicle, "second", "2026-01-02", 110, 10, 10, domain.FullFill{}),
		event(t, vehicle, "third", "2026-01-03", 120, 10, 10, domain.FullFill{}),
		event(t, vehicle, "fourth", "2026-01-04", 130, 10, 10, domain.FullFill{}),
	}
}
