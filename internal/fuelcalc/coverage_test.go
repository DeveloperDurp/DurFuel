package fuelcalc

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"gitlab.com/fueltracker/fueltracker/internal/domain"
)

func TestDecimal_helpers_areZeroSafe(t *testing.T) {
	// Given
	value := zero()

	// When
	quotient, err := value.div(parse("0"))

	// Then
	require.ErrorIs(t, err, domain.ErrZeroDenominator)
	require.Equal(t, "0", value.String())
	require.Equal(t, "0", parse("not-a-number").String())
	require.Equal(t, "0", moneyAmount(domain.Money{}).String())
	require.Equal(t, "0", quotient.String())
	require.Equal(t, "2", value.add(parse("2")).String())
	require.Equal(t, "2", parse("2").add(value).String())
	require.Equal(t, "0", value.add(Decimal{}).String())
	require.Equal(t, "0", value.mul(Decimal{}).String())
	require.Equal(t, "0", Decimal{}.mul(parse("2")).String())
	quotient, err = Decimal{}.div(parse("2"))
	require.NoError(t, err)
	require.Equal(t, "0", quotient.String())
	require.Equal(t, GapMissingDistance, func() GapReason {
		_, reason := intervalDistance(Event{}, Event{}, Odometer, zero())
		return reason
	}())
	validOdometer := distance(t, "100", domain.Kilometers)
	zeroOdometer := distance(t, "0", domain.Kilometers)
	_, reason := intervalDistance(Event{Odometer: validOdometer}, Event{Odometer: zeroOdometer}, Odometer, zero())
	require.Equal(t, GapMissingDistance, reason)
	require.Equal(t, "0", decimalOf(domain.Volume{}).String())
	gallon, err := domain.NewVolume(domain.RawDecimal("1"), domain.GallonsUS)
	require.NoError(t, err)
	require.Equal(t, "3.785412", decimalOf(gallon).String())
	imperialGallon, err := domain.NewVolume(domain.RawDecimal("1"), domain.GallonsImperial)
	require.NoError(t, err)
	require.Equal(t, "4.54609", decimalOf(imperialGallon).String())
	require.Equal(t, "0", canonicalDistance(domain.Distance{}).String())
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

func TestCalculationBranches_labelZeroAndInvalidInputs(t *testing.T) {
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
	_, reason := intervalDistance(Event{}, Event{}, Odometer, zero())
	require.Equal(t, GapMissingDistance, reason)
	validDistance := distance(t, "100", domain.Kilometers)
	_, reason = intervalDistance(Event{Odometer: validDistance}, Event{}, Odometer, zero())
	require.Equal(t, GapMissingDistance, reason)
}

func TestPeriods_sortBucketsByStart(t *testing.T) {
	// Given
	vehicle, err := domain.NewVehicleID(domain.RawID("car-1"))
	require.NoError(t, err)
	firstID, err := domain.NewFillID(domain.RawID("first"))
	require.NoError(t, err)
	secondID, err := domain.NewFillID(domain.RawID("second"))
	require.NoError(t, err)
	intervals := []Interval{
		{EndingID: secondID, VehicleID: vehicle, EndedAt: time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC), Distance: parse("2"), Volume: parse("1")},
		{EndingID: firstID, VehicleID: vehicle, EndedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), Distance: parse("1"), Volume: parse("1")},
	}

	// When
	result := periods(intervals, 31*24*time.Hour)

	// Then
	require.Len(t, result, 2)
	require.True(t, result[0].Start.Before(result[1].Start))
}
