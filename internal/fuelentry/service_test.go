package fuelentry

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"gitlab.com/fueltracker/fueltracker/internal/store"
)

func TestService_createRequiresExplicitDuplicateConfirmation(t *testing.T) {
	// Given an entry input and an advisory duplicate reported by the repository.
	repository := &duplicateRepository{}
	service := NewService(repository, fixedFuelEntryClock)
	input := Input{
		OccurredAt: time.Date(2026, 8, 20, 12, 0, 0, 0, time.UTC),
		FillStatus: "full", VehicleMode: "odometer", EpochID: repository.epoch,
		Distance: "100", DistanceUnit: "mi", Volume: "10", VolumeUnit: "gal_us",
		UnitPrice: "3", Currency: "USD",
	}

	// When creation is attempted without explicit confirmation.
	created, err := service.Create(context.Background(), repository.owner, repository.vehicle, input)

	// Then the advisory blocks only this attempt and does not write anything.
	require.ErrorIs(t, err, ErrDuplicateConfirmationRequired)
	require.Nil(t, created)
	require.Equal(t, 0, repository.creates)

	// When the same input is explicitly confirmed.
	input.ConfirmDuplicate = true
	created, err = service.Create(context.Background(), repository.owner, repository.vehicle, input)

	// Then the entry is created exactly once.
	require.NoError(t, err)
	require.NotNil(t, created)
	require.Equal(t, 1, repository.creates)
}

type duplicateRepository struct {
	owner, vehicle, epoch uuid.UUID
	creates               int
}

func (r *duplicateRepository) DuplicateExists(context.Context, uuid.UUID, uuid.UUID, time.Time) (bool, error) {
	return true, nil
}

func (r *duplicateRepository) CreateEntry(_ context.Context, input store.EntryInput) (store.Entry, error) {
	r.creates++
	return store.Entry{ID: input.ID, UserID: input.UserID, VehicleID: input.VehicleID, RowVersion: 1}, nil
}

func (r *duplicateRepository) GetEntry(context.Context, uuid.UUID, uuid.UUID) (store.Entry, error) {
	return store.Entry{}, store.ErrNotFound
}

func (r *duplicateRepository) ListEntries(context.Context, uuid.UUID, uuid.UUID, *store.Cursor, int32) ([]store.Entry, error) {
	return nil, nil
}

func (r *duplicateRepository) UpdateEntryAndGet(context.Context, store.EntryInput, int64) (store.Entry, error) {
	return store.Entry{}, store.ErrNotFound
}

func (r *duplicateRepository) DeleteEntryAndGet(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, int64) (store.Entry, error) {
	return store.Entry{}, store.ErrNotFound
}

func (r *duplicateRepository) ListStatsInputs(context.Context, uuid.UUID, uuid.UUID, time.Time, time.Time) ([]store.StatsInput, error) {
	return nil, nil
}

func fixedFuelEntryClock() time.Time {
	return time.Date(2026, 8, 23, 12, 0, 0, 0, time.UTC)
}
