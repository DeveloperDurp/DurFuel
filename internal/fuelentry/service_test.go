package fuelentry

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"gitlab.com/fueltracker/fueltracker/internal/fuelcalc"
	"gitlab.com/fueltracker/fueltracker/internal/store"
)

func TestService_createRequiresExplicitDuplicateConfirmation(t *testing.T) {
	// Given an entry input and an advisory duplicate reported by the repository.
	repository := &memoryRepository{duplicate: true}
	service := NewService(repository, fixedFuelEntryClock)
	input := Input{
		OccurredAt: time.Date(2026, 8, 20, 12, 0, 0, 0, time.UTC),
		FillStatus: "full", VehicleMode: "odometer", EpochID: uuid.Nil,
		Distance: "100", DistanceUnit: "mi", Volume: "10", VolumeUnit: "gal_us",
		UnitPrice: "3", Currency: "USD",
	}

	// When creation is attempted without explicit confirmation.
	created, err := service.Create(context.Background(), uuid.Nil, uuid.Nil, input)

	// Then the advisory blocks only this attempt and does not write anything.
	require.ErrorIs(t, err, ErrDuplicateConfirmationRequired)
	require.Nil(t, created)
	require.Empty(t, repository.entries)

	// When the same input is explicitly confirmed.
	input.ConfirmDuplicate = true
	created, err = service.Create(context.Background(), uuid.Nil, uuid.Nil, input)

	// Then the entry is created exactly once.
	require.NoError(t, err)
	require.NotNil(t, created)
	require.Len(t, repository.entries, 1)
}

func fixedFuelEntryClock() time.Time {
	return time.Date(2026, 8, 23, 12, 0, 0, 0, time.UTC)
}

func TestParseInput_distancePair(t *testing.T) {
	for _, input := range []Input{
		{VehicleMode: "none", Distance: "5", DistanceUnit: "km", Volume: "2", VolumeUnit: "l", FillStatus: "full"},
		{VehicleMode: "trip", DistanceUnit: "mi", Volume: "2", VolumeUnit: "l", FillStatus: "partial"},
	} {
		parsed, err := parseInput(uuid.Nil, uuid.Nil, uuid.Nil, input)
		require.NoError(t, err)
		require.Nil(t, parsed.DistanceInput)
		require.Nil(t, parsed.DistanceUnit)
	}
}

func TestParseInput_invalidTokens(t *testing.T) {
	for _, tc := range []struct{ status, distance, volume string }{
		{"invalid", "km", "l"}, {"full", "yards", "l"}, {"full", "", "l"}, {"partial", "mi", "gallon"}, {"full", "mi", ""}, {"missed", "yards", ""},
	} {
		input := Input{VehicleMode: "odometer", Distance: "5", DistanceUnit: tc.distance, Volume: "2", VolumeUnit: tc.volume, FillStatus: tc.status}
		if tc.status == "missed" {
			input.Volume = ""
		}
		_, err := parseInput(uuid.Nil, uuid.Nil, uuid.Nil, input)
		require.ErrorIs(t, err, ErrInvalidInput, tc)
	}
}

func TestService_validatesBeforeChronologyAndDuplicates(t *testing.T) {
	repo := &memoryRepository{duplicate: true}
	svc := NewService(repo, fixedFuelEntryClock)
	input := Input{VehicleMode: "odometer", Distance: "invalid", DistanceUnit: "km", Volume: "2", VolumeUnit: "l", FillStatus: "full"}
	_, err := svc.Create(t.Context(), uuid.Nil, uuid.Nil, input)
	require.ErrorIs(t, err, ErrInvalidInput)
	_, err = svc.Update(t.Context(), uuid.Nil, uuid.Nil, uuid.New(), input, 1)
	require.ErrorIs(t, err, ErrInvalidInput)
	input.Distance = "5"
	input.Volume = "0"
	_, err = svc.Create(t.Context(), uuid.Nil, uuid.Nil, input)
	require.ErrorIs(t, err, ErrZeroVolume)
	require.Zero(t, repo.historyReads)
	require.Zero(t, repo.duplicateChecks)
}

func TestService_nextCursorRequiresAnotherEntry(t *testing.T) {
	repo := &memoryRepository{entries: []store.Entry{{ID: uuid.New()}, {ID: uuid.New()}}}
	svc := NewService(repo, fixedFuelEntryClock)
	page, err := svc.ListByTag(t.Context(), uuid.Nil, uuid.Nil, "", nil, 2)
	require.NoError(t, err)
	require.Len(t, page.Entries, 2)
	require.Nil(t, page.NextCursor)
	page, err = svc.ListByTag(t.Context(), uuid.Nil, uuid.Nil, "", nil, 1)
	require.NoError(t, err)
	require.Len(t, page.Entries, 1)
	require.NotNil(t, page.NextCursor)
	require.Equal(t, repo.entries[0].ID, page.NextCursor.ID)
	for _, limit := range []int32{-1, 0, math.MaxInt32} {
		_, err = svc.ListByTag(t.Context(), uuid.Nil, uuid.Nil, "", nil, limit)
		require.ErrorIs(t, err, ErrInvalidInput)
	}
}

func TestRecompute_multipliesPriceInOriginalUnit(t *testing.T) {
	first := store.StatsInput{ID: uuid.New(), VehicleMode: "odometer", FillStatus: "full", DistanceInput: textPtr("100"), DistanceUnit: textPtr("mi"), Volume: textPtr("10"), VolumeUnit: textPtr("gal_us")}
	second := first
	second.ID = uuid.New()
	second.OccurredAt = fixedFuelEntryClock()
	second.DistanceInput = textPtr("110")
	second.Volume = textPtr("2.000001")
	second.UnitPrice = textPtr("3.000001")
	second.Currency = textPtr("USD")
	events, err := EventsFromEntries([]store.StatsInput{first, second})
	require.NoError(t, err)
	result, err := fuelcalc.Recompute(events, fuelcalc.Config{Mode: fuelcalc.Odometer})
	require.NoError(t, err)
	require.Equal(t, "6000005000001/1000000000000", result.Totals.Spend["USD"].Rat().RatString())
}

func TestEventsFromEntries_preservesTripUnitsAndMissedMarkers(t *testing.T) {
	input := Input{FillStatus: "partial", VehicleMode: "trip", Distance: "2", DistanceUnit: " MI ", Volume: "3", VolumeUnit: " GAL_US "}
	parsed, err := parseInput(uuid.Nil, uuid.New(), uuid.New(), input)
	require.NoError(t, err)
	require.Equal(t, "mi", *parsed.DistanceUnit)
	require.Equal(t, "gal_us", *parsed.VolumeUnit)
	events, err := EventsFromEntries([]store.StatsInput{{
		VehicleID: parsed.VehicleID, ID: parsed.ID, VehicleMode: parsed.VehicleMode, FillStatus: parsed.FillStatus,
		DistanceInput: parsed.DistanceInput, DistanceUnit: parsed.DistanceUnit, Volume: parsed.Volume, VolumeUnit: parsed.VolumeUnit,
	}, {VehicleID: parsed.VehicleID, ID: uuid.New(), FillStatus: "missed"}})
	require.NoError(t, err)
	require.Len(t, events, 2)
	require.Equal(t, parsed.VehicleID.String(), events[0].VehicleID.String())
	require.Equal(t, "2", events[0].TripDistance.String())
	require.Equal(t, "mi", events[0].TripDistance.Unit().String())
	require.True(t, events[1].Missed)
	require.True(t, events[1].Volume.Value().IsZero())
}

func TestRecompute_preservesTotalsAcrossTrackingModes(t *testing.T) {
	vehicle, odometer, trip := uuid.New(), uuid.New(), uuid.New()
	fill := func(day int, epoch uuid.UUID, mode, distance, status string) store.StatsInput {
		return store.StatsInput{
			ID: uuid.New(), VehicleID: vehicle, EpochID: epoch, VehicleMode: mode,
			OccurredAt: fixedFuelEntryClock().AddDate(0, 0, day), FillStatus: status,
			DistanceInput: textPtr(distance), DistanceUnit: textPtr("km"),
			Volume: textPtr("5"), VolumeUnit: textPtr("l"), UnitPrice: textPtr("2"), Currency: textPtr("USD"),
		}
	}
	events, err := EventsFromEntries([]store.StatsInput{
		fill(0, odometer, "odometer", "100", "full"),
		fill(1, odometer, "odometer", "160", "full"),
		fill(2, trip, "trip", "15", "full"),
		fill(3, trip, "trip", "30", "partial"),
		fill(4, trip, "trip", "50", "full"),
	})
	require.NoError(t, err)
	for _, mode := range []fuelcalc.Mode{fuelcalc.Trip, fuelcalc.Odometer} {
		result, calcErr := fuelcalc.Recompute(events, fuelcalc.Config{Mode: mode})
		require.NoError(t, calcErr)
		require.Len(t, result.Intervals, 5)
		require.Equal(t, fuelcalc.GapEpochBoundary, result.Intervals[2].Gap.Reason)
		require.Equal(t, "140", result.Totals.Distance.String())
		require.Equal(t, "15", result.Totals.Volume.String())
		require.Equal(t, "30", result.Totals.Spend["USD"].String())
	}
}
