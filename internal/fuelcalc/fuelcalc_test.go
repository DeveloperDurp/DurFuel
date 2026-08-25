package fuelcalc

import (
	"fmt"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"pgregory.net/rapid"

	"gitlab.com/fueltracker/fueltracker/internal/domain"
)

func TestRecompute_assignsEconomyToEndingFull(t *testing.T) {
	// Given
	vehicle, err := domain.NewVehicleID(domain.RawID("car-1"))
	require.NoError(t, err)
	first := event(t, vehicle, "first", "2026-01-01", 100, 0, 0, domain.FullFill{})
	second := event(t, vehicle, "second", "2026-01-10", 110, 10, 10, domain.FullFill{})

	// When
	result, err := Recompute([]Event{first, second}, Config{Mode: Odometer})

	// Then
	require.NoError(t, err)
	require.Len(t, result.Intervals, 2)
	require.Equal(t, "10", result.Intervals[1].Distance.String())
	require.Equal(t, "10", result.Intervals[1].Volume.String())
	require.Equal(t, "1", result.Intervals[1].Economy.String())
	require.Equal(t, second.ID, result.Intervals[1].EndingID)
	require.False(t, result.Intervals[0].Gap.Valid())
}

func TestRecompute_labelsMissedChainWithoutEconomy(t *testing.T) {
	// Given
	vehicle, err := domain.NewVehicleID(domain.RawID("car-1"))
	require.NoError(t, err)
	events := []Event{
		event(t, vehicle, "first", "2026-01-01", 100, 0, 0, domain.FullFill{}),
		missedEvent(t, vehicle, "missed", "2026-01-05"),
		event(t, vehicle, "next", "2026-01-10", 110, 10, 10, domain.FullFill{}),
	}

	// When
	result, err := Recompute(events, Config{Mode: Odometer})

	// Then
	require.NoError(t, err)
	require.Equal(t, GapMissedMarker, result.Intervals[2].Gap.Reason)
	require.False(t, result.Intervals[2].Gap.Valid())
	require.True(t, result.Intervals[2].Economy.IsZero())
}

func TestRecompute_accumulatesPartialsAndUsesTripDistance(t *testing.T) {
	// Given
	vehicle, err := domain.NewVehicleID(domain.RawID("car-1"))
	require.NoError(t, err)
	first := event(t, vehicle, "first", "2026-01-01", 0, 0, 0, domain.FullFill{})
	partial := event(t, vehicle, "partial", "2026-01-02", 0, 5, 5, domain.PartialFill{})
	partial.TripDistance = distance(t, "2", domain.Miles)
	ending := event(t, vehicle, "ending", "2026-01-03", 0, 5, 5, domain.FullFill{})
	ending.TripDistance = distance(t, "8", domain.Miles)

	// When
	result, err := Recompute([]Event{first, partial, ending}, Config{Mode: Trip})

	// Then
	require.NoError(t, err)
	require.Equal(t, "16.09344", result.Intervals[2].Distance.String())
	require.Equal(t, "10", result.Intervals[2].Volume.String())
	require.Equal(t, "1.609344", result.Intervals[2].Economy.String())
}

func TestRecompute_sumsMixedUnitTripDistancesAndMultiplePartials(t *testing.T) {
	// Given
	vehicle, err := domain.NewVehicleID(domain.RawID("car-1"))
	require.NoError(t, err)
	first := event(t, vehicle, "a", "2026-01-01", 0, 0, 0, domain.FullFill{})
	first.TripDistance = distance(t, "0", domain.Kilometers)
	partialOne := event(t, vehicle, "b", "2026-01-02", 0, 5, 5, domain.PartialFill{})
	partialOne.TripDistance = distance(t, "2", domain.Miles)
	partialTwo := event(t, vehicle, "c", "2026-01-03", 0, 3, 3, domain.PartialFill{})
	partialTwo.TripDistance = distance(t, "1", domain.Kilometers)
	ending := event(t, vehicle, "d", "2026-01-04", 0, 5, 5, domain.FullFill{})
	ending.TripDistance = distance(t, "0", domain.Kilometers)

	// When
	result, err := Recompute([]Event{first, partialOne, partialTwo, ending}, Config{Mode: Trip})

	// Then
	require.NoError(t, err)
	require.Equal(t, "4.218688", result.Intervals[3].Distance.String())
	require.Equal(t, "13", result.Intervals[3].Volume.String())
}

func TestRecompute_marksRollbackAndZeroDistanceAsGaps(t *testing.T) {
	// Given
	vehicle, err := domain.NewVehicleID(domain.RawID("car-1"))
	require.NoError(t, err)
	events := []Event{
		event(t, vehicle, "a", "2026-01-01", 100, 0, 0, domain.FullFill{}),
		event(t, vehicle, "b", "2026-01-02", 90, 5, 5, domain.FullFill{}),
		event(t, vehicle, "c", "2026-01-03", 90, 5, 5, domain.FullFill{}),
	}

	// When
	result, err := Recompute(events, Config{Mode: Odometer})

	// Then
	require.NoError(t, err)
	require.Equal(t, GapOdometerRollback, result.Intervals[1].Gap.Reason)
	require.Equal(t, GapZeroDistance, result.Intervals[2].Gap.Reason)
	require.True(t, result.Totals.Economy.IsZero())
}

func TestRecompute_reestablishesVehicleAndEpochBaselines(t *testing.T) {
	// Given
	firstVehicle, err := domain.NewVehicleID(domain.RawID("car-1"))
	require.NoError(t, err)
	secondVehicle, err := domain.NewVehicleID(domain.RawID("car-2"))
	require.NoError(t, err)
	a := event(t, firstVehicle, "a", "2026-01-01", 100, 0, 0, domain.FullFill{})
	b := event(t, firstVehicle, "b", "2026-01-02", 110, 10, 10, domain.FullFill{})
	c := event(t, secondVehicle, "c", "2026-01-03", 200, 10, 10, domain.FullFill{})
	d := event(t, secondVehicle, "d", "2026-01-04", 210, 10, 10, domain.FullFill{})
	d.Epoch = "replacement"

	// When
	result, err := Recompute([]Event{a, b, c, d}, Config{Mode: Odometer})

	// Then
	require.NoError(t, err)
	require.Equal(t, GapVehicleBoundary, result.Intervals[2].Gap.Reason)
	require.Equal(t, GapEpochBoundary, result.Intervals[3].Gap.Reason)
}

func TestRecompute_returnsLabeledGapsForMalformedTripHistory(t *testing.T) {
	// Given
	vehicle, err := domain.NewVehicleID(domain.RawID("car-1"))
	require.NoError(t, err)
	first := event(t, vehicle, "a", "2026-01-01", 0, 0, 0, domain.FullFill{})
	ending := event(t, vehicle, "b", "2026-01-02", 0, 10, 10, domain.FullFill{})

	// When
	result, err := Recompute([]Event{first, ending}, Config{Mode: Trip})

	// Then
	require.NoError(t, err)
	require.Equal(t, GapMissingDistance, result.Intervals[1].Gap.Reason)
	require.True(t, result.Intervals[1].Economy.IsZero())
}

func TestRecompute_aggregatesCurrencySeparatelyAndDoesNotMutateInput(t *testing.T) {
	// Given
	vehicle, err := domain.NewVehicleID(domain.RawID("car-1"))
	require.NoError(t, err)
	events := []Event{
		event(t, vehicle, "b", "2026-01-02", 110, 10, 10, domain.FullFill{}),
		event(t, vehicle, "a", "2026-01-01", 100, 0, 0, domain.FullFill{}),
	}
	original := events[0].ID

	// When
	result, err := Recompute(events, Config{Mode: Odometer})

	// Then
	require.NoError(t, err)
	require.Equal(t, original, events[0].ID)
	require.Equal(t, "10", result.Totals.Spend["USD"].String())
	require.Equal(t, "1", result.Totals.Economy.String())
}

func TestRecompute_buildsRollingAndSparsePeriodSeries(t *testing.T) {
	// Given
	vehicle, err := domain.NewVehicleID(domain.RawID("car-1"))
	require.NoError(t, err)
	events := []Event{
		event(t, vehicle, "a", "2026-01-01", 100, 0, 0, domain.FullFill{}),
		event(t, vehicle, "b", "2026-01-02", 110, 10, 10, domain.FullFill{}),
		event(t, vehicle, "c", "2026-01-20", 130, 10, 20, domain.FullFill{}),
	}

	// When
	result, err := Recompute(events, Config{Mode: Odometer, RollingWindow: 14 * 24 * time.Hour, Period: 30 * 24 * time.Hour})

	// Then
	require.NoError(t, err)
	require.Len(t, result.Rolling, 3)
	require.Equal(t, "1", result.Rolling[1].Economy.String())
	require.Equal(t, "2", result.Rolling[2].Economy.String())
	require.Len(t, result.Periods, 2)
	require.Equal(t, "10", result.Periods[0].Distance.String())
	require.Equal(t, "20", result.Periods[1].Distance.String())
}

func TestRecompute_keepsCurrencySpendSeparate(t *testing.T) {
	// Given
	vehicle, err := domain.NewVehicleID(domain.RawID("car-1"))
	require.NoError(t, err)
	first := event(t, vehicle, "a", "2026-01-01", 100, 0, 0, domain.FullFill{})
	ending := event(t, vehicle, "b", "2026-01-02", 110, 10, 10, domain.FullFill{})
	yen, err := domain.NewCurrency(domain.RawCurrency("JPY"))
	require.NoError(t, err)
	ending.Total, err = domain.NewMoney(domain.RawDecimal("1200"), yen)
	require.NoError(t, err)

	// When
	result, err := Recompute([]Event{first, ending}, Config{Mode: Odometer})

	// Then
	require.NoError(t, err)
	require.NotContains(t, result.Totals.Spend, "USD")
	require.Equal(t, "1200", result.Totals.Spend["JPY"].String())
	require.Equal(t, "120", result.Totals.PricePerVolume["JPY"].String())
	require.Equal(t, "120", result.Totals.CostPerDistance["JPY"].String())
}

func TestRecompute_usesCurrencyMatchedDenominators(t *testing.T) {
	// Given
	vehicle, err := domain.NewVehicleID(domain.RawID("car-1"))
	require.NoError(t, err)
	first := event(t, vehicle, "a", "2026-01-01", 100, 0, 0, domain.FullFill{})
	usd := event(t, vehicle, "b", "2026-01-02", 110, 10, 10, domain.FullFill{})
	jpy := event(t, vehicle, "c", "2026-01-03", 120, 20, 200, domain.FullFill{})
	yen, err := domain.NewCurrency(domain.RawCurrency("JPY"))
	require.NoError(t, err)
	jpy.Total, err = domain.NewMoney(domain.RawDecimal("200"), yen)
	require.NoError(t, err)

	// When
	result, err := Recompute([]Event{first, usd, jpy}, Config{Mode: Odometer})

	// Then
	require.NoError(t, err)
	require.Equal(t, "10", result.Totals.DistanceByCurrency["USD"].String())
	require.Equal(t, "10", result.Totals.VolumeByCurrency["USD"].String())
	require.Equal(t, "1", result.Totals.PricePerVolume["USD"].String())
	require.Equal(t, "1", result.Totals.CostPerDistance["USD"].String())
	require.Equal(t, "10", result.Totals.DistanceByCurrency["JPY"].String())
	require.Equal(t, "20", result.Totals.VolumeByCurrency["JPY"].String())
	require.Equal(t, "10", result.Totals.PricePerVolume["JPY"].String())
	require.Equal(t, "20", result.Totals.CostPerDistance["JPY"].String())
}

func TestRecompute_ratioOfTotals_isInvariantUnderDistanceUnitConversion(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		kilometers := rapid.Int64Range(1, 1000).Draw(t, "kilometers")
		liters := rapid.Int64Range(1, 100).Draw(t, "liters")
		vehicle, err := domain.NewVehicleID(domain.RawID("property-car"))
		require.NoError(t, err)
		first := event(t, vehicle, "a", "2026-01-01", 100, 0, 0, domain.FullFill{})
		second := event(t, vehicle, "b", "2026-01-02", 100+float64(kilometers), float64(liters), float64(liters), domain.FullFill{})
		base, err := Recompute([]Event{first, second}, Config{Mode: Odometer})
		require.NoError(t, err)
		convertedFirst := event(t, vehicle, "a", "2026-01-01", 100, 0, 0, domain.FullFill{})
		convertedFirst.Odometer = distance(t, "62.137119", domain.Miles)
		convertedSecond := event(t, vehicle, "b", "2026-01-02", 100+float64(kilometers)*0.621371192, float64(liters), float64(liters), domain.FullFill{})
		convertedSecond.Odometer = distance(t, fmt.Sprintf("%.6f", 62.137119+float64(kilometers)*0.621371192), domain.Miles)
		converted, err := Recompute([]Event{convertedFirst, convertedSecond}, Config{Mode: Odometer})
		require.NoError(t, err)
		baseValue, err := strconv.ParseFloat(base.Intervals[1].Economy.String(), 64)
		require.NoError(t, err)
		convertedValue, err := strconv.ParseFloat(converted.Intervals[1].Economy.String(), 64)
		require.NoError(t, err)
		require.InDelta(t, baseValue, convertedValue, 0.00001)
	})
}

type testT interface {
	Helper()
	Errorf(string, ...any)
	FailNow()
}

func event(t testT, vehicle domain.VehicleID, id, date string, odo, volume, total float64, status domain.FillStatus) Event {
	t.Helper()
	fillID, err := domain.NewFillID(domain.RawID(id))
	require.NoError(t, err)
	when, err := time.Parse("2006-01-02", date)
	require.NoError(t, err)
	odometer, err := domain.NewDistance(domain.RawDecimal(format(odo)), domain.Kilometers)
	require.NoError(t, err)
	fuel, err := domain.NewVolume(domain.RawDecimal(format(volume)), domain.Liters)
	require.NoError(t, err)
	currency, err := domain.NewCurrency(domain.RawCurrency("USD"))
	require.NoError(t, err)
	money, err := domain.NewMoney(domain.RawDecimal(format(total)), currency)
	require.NoError(t, err)
	return Event{ID: fillID, VehicleID: vehicle, OccurredOn: when, Status: status, Odometer: odometer, Volume: fuel, Total: money}
}

func missedEvent(t testT, vehicle domain.VehicleID, id, date string) Event {
	t.Helper()
	fillID, err := domain.NewFillID(domain.RawID(id))
	require.NoError(t, err)
	when, err := time.Parse("2006-01-02", date)
	require.NoError(t, err)
	return Event{ID: fillID, VehicleID: vehicle, OccurredOn: when, Missed: true}
}

func distance(t testT, raw string, unit domain.DistanceUnit) domain.Distance { //nolint:unparam // tests exercise both canonical and converted units.
	t.Helper()
	value, err := domain.NewDistance(domain.RawDecimal(raw), unit)
	require.NoError(t, err)
	return value
}

func format(value float64) string { return fmt.Sprintf("%.0f", value) }
