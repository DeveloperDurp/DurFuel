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
	require.Equal(t, "10", result.Totals.Spend["USD"].String())
	require.Equal(t, "1", result.Totals.PricePerVolume["USD"].String())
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

func TestRecompute_buildsRollingSeries(t *testing.T) {
	// Given
	vehicle, err := domain.NewVehicleID(domain.RawID("car-1"))
	require.NoError(t, err)
	events := []Event{
		event(t, vehicle, "a", "2026-01-01", 100, 0, 0, domain.FullFill{}),
		event(t, vehicle, "b", "2026-01-02", 110, 10, 10, domain.FullFill{}),
		event(t, vehicle, "c", "2026-01-20", 130, 10, 20, domain.FullFill{}),
	}

	// When
	result, err := Recompute(events, Config{Mode: Odometer, RollingWindow: 14 * 24 * time.Hour})

	// Then
	require.NoError(t, err)
	require.Len(t, result.Rolling, 3)
	require.Equal(t, "1", result.Rolling[1].Economy.String())
	require.Equal(t, "2", result.Rolling[2].Economy.String())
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

func distance(t testT, raw string, unit domain.DistanceUnit) domain.Distance {
	t.Helper()
	value, err := domain.NewDistance(domain.RawDecimal(raw), unit)
	require.NoError(t, err)
	return value
}

func format(value float64) string { return fmt.Sprintf("%.0f", value) }

func TestRecompute_tracksPartialPurchasesPerVehicle(t *testing.T) {
	car, err := domain.NewVehicleID("car")
	require.NoError(t, err)
	van, err := domain.NewVehicleID("van")
	require.NoError(t, err)
	partial := event(t, car, "b", "2026-01-02", 110, 5, 10, domain.PartialFill{})
	yen, err := domain.NewCurrency("JPY")
	require.NoError(t, err)
	closing := event(t, car, "d", "2026-01-04", 130, 10, 0, domain.FullFill{})
	closing.Total, err = domain.NewMoney("500", yen)
	require.NoError(t, err)
	result, err := Recompute([]Event{
		event(t, car, "a", "2026-01-01", 100, 3, 9, domain.FullFill{}),
		partial, event(t, van, "c", "2026-01-03", 200, 4, 3, domain.FullFill{}), closing,
		event(t, van, "e", "2026-01-05", 220, 2, 4, domain.FullFill{}),
	}, Config{Mode: Odometer})
	require.NoError(t, err)
	require.Equal(t, "14", result.Totals.Spend["USD"].String())
	require.Equal(t, "500", result.Totals.Spend["JPY"].String())
	require.Equal(t, "2", result.Totals.PricePerVolume["USD"].String())
	require.Equal(t, "50", result.Totals.PricePerVolume["JPY"].String())
	require.Equal(t, "50", result.Totals.Distance.String())
	require.Equal(t, "17", result.Totals.Volume.String())
	require.Equal(t, "30", result.Totals.DistanceByCurrency["JPY"].String())
	require.Equal(t, "50", result.Totals.DistanceByCurrency["USD"].String())
}

func TestRecompute_unpricedFillsDoNotCreateCurrency(t *testing.T) {
	car, err := domain.NewVehicleID("car")
	require.NoError(t, err)
	first := event(t, car, "a", "2026-01-01", 100, 0, 0, domain.FullFill{})
	last := event(t, car, "c", "2026-01-03", 120, 5, 0, domain.FullFill{})
	last.Total = domain.Money{}
	result, err := Recompute([]Event{first, last}, Config{Mode: Odometer})
	require.NoError(t, err)
	require.Empty(t, result.Totals.Spend)
	require.Empty(t, result.Totals.PricePerVolume)
	require.Empty(t, result.Totals.CostPerDistance)
	require.Empty(t, result.Totals.VolumeByCurrency)
	require.Empty(t, result.Totals.DistanceByCurrency)
	require.Equal(t, "4", result.Totals.Economy.String())
	partial := event(t, car, "b", "2026-01-02", 110, 3, 6, domain.PartialFill{})
	result, err = Recompute([]Event{first, partial, last}, Config{Mode: Odometer})
	require.NoError(t, err)
	require.Equal(t, "6", result.Totals.Spend["USD"].String())
	require.Equal(t, "2", result.Totals.PricePerVolume["USD"].String())
	require.Equal(t, "8", result.Totals.Volume.String())
}

func TestRecompute_ordersEqualTimestampsByFillID(t *testing.T) {
	// Given
	vehicle, err := domain.NewVehicleID(domain.RawID("car-1"))
	require.NoError(t, err)
	first := event(t, vehicle, "a", "2026-01-01", 100, 0, 0, domain.FullFill{})
	second := event(t, vehicle, "b", "2026-01-01", 110, 10, 10, domain.FullFill{})

	// When
	result, err := Recompute([]Event{second, first}, Config{Mode: Odometer})

	// Then
	require.NoError(t, err)
	require.Equal(t, second.ID, result.Intervals[1].EndingID)
	require.Equal(t, "10", result.Intervals[1].Distance.String())
}

func TestRecompute_zeroVolumeGap(t *testing.T) {
	// Given
	vehicle, err := domain.NewVehicleID(domain.RawID("car-1"))
	require.NoError(t, err)
	zeroVolumeFirst := event(t, vehicle, "a", "2026-01-01", 100, 0, 0, domain.FullFill{})
	zeroVolumeSecond := event(t, vehicle, "b", "2026-01-02", 110, 0, 0, domain.FullFill{})

	// When
	result, err := Recompute([]Event{zeroVolumeFirst, zeroVolumeSecond}, Config{Mode: Odometer})

	// Then
	require.NoError(t, err)
	require.Equal(t, GapZeroVolume, result.Intervals[1].Gap.Reason)
}

func TestRecompute_missedChainsNeverYieldEconomyBeforeNewBaseline(t *testing.T) {
	for partialCount := range 6 {
		vehicle, err := domain.NewVehicleID(domain.RawID("property-car"))
		require.NoError(t, err)
		events := make([]Event, 0, partialCount+5)
		events = append(events,
			event(t, vehicle, "baseline", "2026-01-01", 100, 0, 0, domain.FullFill{}),
			event(t, vehicle, "valid-before-miss", "2026-01-02", 110, 10, 10, domain.FullFill{}),
			missedEvent(t, vehicle, "missed", "2026-01-03"),
		)
		for index := range partialCount {
			events = append(events, event(t, vehicle, "partial-"+strconv.Itoa(index), "2026-01-04", 0, 1, 1, domain.PartialFill{}))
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
		require.Equal(t, "20", result.Totals.Spend["USD"].String())
	}
}

func TestRecompute_missingOdometerAndGallonConversions(t *testing.T) {
	vehicle, err := domain.NewVehicleID("car")
	require.NoError(t, err)
	first := event(t, vehicle, "a", "2026-01-01", 100, 0, 0, domain.FullFill{})
	last := event(t, vehicle, "b", "2026-01-02", 110, 0, 0, domain.FullFill{})
	for unit, want := range map[domain.VolumeUnit]string{domain.Liters: "1", domain.GallonsUS: "3.785412", domain.GallonsImperial: "4.54609"} {
		last.Volume, err = domain.NewVolume("1", unit)
		require.NoError(t, err)
		result, calcErr := Recompute([]Event{first, last}, Config{Mode: Odometer})
		require.NoError(t, calcErr)
		require.Equal(t, want, result.Totals.Volume.String())
	}
	for _, missing := range []domain.Distance{{}, distance(t, "0", domain.Kilometers)} {
		last.Odometer = missing
		result, calcErr := Recompute([]Event{first, last}, Config{Mode: Odometer})
		require.NoError(t, calcErr)
		require.Equal(t, GapMissingDistance, result.Intervals[1].Gap.Reason)
	}
}

func TestRecompute_backdatedPartialBreaksTheOpenEpoch(t *testing.T) {
	vehicle, err := domain.NewVehicleID("car")
	require.NoError(t, err)
	events := []Event{
		event(t, vehicle, "a", "2026-01-01", 100, 10, 20, domain.FullFill{}),
		event(t, vehicle, "b", "2026-01-02", 105, 2, 4, domain.PartialFill{}),
		event(t, vehicle, "c", "2026-01-03", 5, 3, 9, domain.PartialFill{}),
		event(t, vehicle, "d", "2026-01-04", 120, 5, 10, domain.FullFill{}),
		event(t, vehicle, "e", "2026-01-05", 130, 4, 8, domain.FullFill{}),
	}
	events[2].Epoch = "replacement"

	result, err := Recompute(events, Config{Mode: Odometer})
	require.NoError(t, err)
	require.Equal(t, GapEpochBoundary, result.Intervals[3].Gap.Reason)
	require.Empty(t, result.Intervals[3].Purchases)
	require.True(t, result.Intervals[4].Gap.Valid())
	require.Equal(t, "8", result.Totals.Spend["USD"].String())
	require.Equal(t, "4", result.Totals.VolumeByCurrency["USD"].String())
	require.Equal(t, "10", result.Totals.DistanceByCurrency["USD"].String())
}
