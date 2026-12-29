package main

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"gitlab.com/fueltracker/fueltracker/internal/store"
	"gitlab.com/fueltracker/fueltracker/internal/vehicle"
)

func TestStatsInputsMatchOrderedBoundedHistory(t *testing.T) {
	f := newFakeFuelEntries()
	f.reset()
	vehicle := uuid.New()
	seedDashboardEntries(f, testUser, vehicle, uuid.New())
	from := time.Date(2026, 8, 17, 14, 30, 0, 0, time.UTC)
	until := time.Date(2026, 8, 24, 8, 45, 0, 0, time.UTC)
	tie := uuid.MustParse("00000000-0000-0000-0000-000000000100")
	f.entries[tie] = store.Entry{ID: tie, UserID: testUser, VehicleID: vehicle, OccurredAt: from}
	// Production includes at most the 1000 most recent rows before From.
	for i := 1; i <= 1000; i++ {
		id := uuid.New()
		f.entries[id] = store.Entry{ID: id, UserID: testUser, VehicleID: vehicle, OccurredAt: from.Add(-time.Duration(i) * time.Minute)}
	}
	rows, err := f.ListStatsInputs(t.Context(), testUser, vehicle, from, until)
	require.NoError(t, err)
	require.Len(t, rows, 1002)
	require.Equal(t, from.Add(-1000*time.Minute), rows[0].OccurredAt)
	require.Equal(t, tie, rows[1000].ID)
	last := rows[1001]
	require.Equal(t, f.epoch, last.EpochID)
	require.Equal(t, new("3.52"), last.UnitPrice)
	require.Equal(t, new("USD"), last.Currency)
}

func TestUpdateRejectsForeignOwnerAndVehicle(t *testing.T) {
	f := newFakeFuelEntries()
	input := store.EntryInput{ID: uuid.New(), UserID: testUser, VehicleID: uuid.New()}
	original, err := f.CreateEntryTransactional(t.Context(), input)
	require.NoError(t, err)
	for _, foreign := range []store.EntryInput{
		{ID: input.ID, UserID: otherUser, VehicleID: input.VehicleID},
		{ID: input.ID, UserID: testUser, VehicleID: uuid.New()},
	} {
		_, err = f.UpdateEntryTransactional(t.Context(), foreign, original.RowVersion)
		require.ErrorIs(t, err, store.ErrNotFound)
	}
	got, err := f.GetEntry(t.Context(), testUser, input.ID)
	require.NoError(t, err)
	require.Equal(t, original, got)
}

func TestCSVResolvesOwnedVehiclesByID(t *testing.T) {
	vehicles := &fakeVehicles{}
	_, van, _ := vehicles.seedDashboard(otherUser)
	csv := newFakeCSV(vehicles)
	item, err := csv.GetVehicle(t.Context(), otherUser, van)
	require.NoError(t, err)
	require.Equal(t, "Workshop Van", item.Name)
	_, err = csv.GetVehicle(t.Context(), testUser, van)
	require.ErrorIs(t, err, store.ErrNotFound)
}

func TestVehicleFixtureSharesOwnerScopedLifecycle(t *testing.T) {
	ctx := t.Context()
	repo := &fakeVehicles{}
	repo.seed(testUser)
	service := vehicle.NewService(repo, time.Now)
	items, err := service.List(ctx, testUser)
	require.NoError(t, err)
	require.Len(t, items, 1)
	item := items[0]
	require.Equal(t, "E2E vehicle", item.Nickname)
	foreign, err := service.List(ctx, otherUser)
	require.NoError(t, err)
	require.Empty(t, foreign)

	retired, err := service.Retire(ctx, testUser, item.ID, item.Version)
	require.NoError(t, err)
	require.True(t, retired.Retired)
	_, err = service.Reactivate(ctx, testUser, item.ID, item.Version)
	require.ErrorIs(t, err, store.ErrConflict)
	active, err := service.ListActive(ctx, testUser)
	require.NoError(t, err)
	require.Empty(t, active)
	restored, err := service.Reactivate(ctx, testUser, item.ID, retired.Version)
	require.NoError(t, err)
	require.False(t, restored.Retired)
}
