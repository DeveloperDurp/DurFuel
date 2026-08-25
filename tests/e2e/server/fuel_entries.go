package main

import (
	"context"
	"sort"
	"sync"
	"time"

	"github.com/google/uuid"

	"gitlab.com/fueltracker/fueltracker/internal/store"
)

type fakeFuelEntries struct {
	entries   map[uuid.UUID]store.Entry
	mu        sync.Mutex
	epoch     uuid.UUID
	duplicate bool
}

func newFakeFuelEntries() *fakeFuelEntries {
	return &fakeFuelEntries{entries: make(map[uuid.UUID]store.Entry)}
}

func (f *fakeFuelEntries) reset() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.entries = make(map[uuid.UUID]store.Entry)
	f.epoch = uuid.New()
	f.duplicate = false
}

func (f *fakeFuelEntries) setDuplicate(value bool) {
	f.mu.Lock()
	f.duplicate = value
	f.mu.Unlock()
}

func (f *fakeFuelEntries) DuplicateExists(_ context.Context, _ uuid.UUID, _ uuid.UUID, _ time.Time) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.duplicate, nil
}

func (f *fakeFuelEntries) CreateEntry(_ context.Context, input store.EntryInput) (store.Entry, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	entry := entryFromInput(input, 1)
	f.entries[entry.ID] = entry
	return entry, nil
}

func (f *fakeFuelEntries) GetEntry(_ context.Context, ownerID, entryID uuid.UUID) (store.Entry, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	entry, ok := f.entries[entryID]
	if !ok || entry.UserID != ownerID {
		return store.Entry{}, store.ErrNotFound
	}
	return entry, nil
}

func (f *fakeFuelEntries) ListEntries(
	_ context.Context, ownerID, vehicleID uuid.UUID, cursor *store.Cursor, limit int32,
) ([]store.Entry, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	entries := make([]store.Entry, 0, len(f.entries))
	for _, entry := range f.entries {
		if entry.UserID != ownerID || entry.VehicleID != vehicleID {
			continue
		}
		if cursor != nil && !entry.OccurredAt.Before(cursor.OccurredAt) {
			continue
		}
		entries = append(entries, entry)
	}
	sort.Slice(entries, func(left, right int) bool { return entries[left].OccurredAt.After(entries[right].OccurredAt) })
	if limit > 0 && len(entries) > int(limit) {
		entries = entries[:int(limit)]
	}
	return entries, nil
}

func (f *fakeFuelEntries) UpdateEntryAndGet(
	_ context.Context, input store.EntryInput, version int64,
) (store.Entry, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	current, ok := f.entries[input.ID]
	if !ok || current.RowVersion != version {
		return store.Entry{}, store.ErrConflict
	}
	updated := entryFromInput(input, version+1)
	f.entries[input.ID] = updated
	return updated, nil
}

func (f *fakeFuelEntries) DeleteEntryAndGet(
	_ context.Context, ownerID, vehicleID, entryID uuid.UUID, version int64,
) (store.Entry, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	entry, ok := f.entries[entryID]
	if !ok || entry.UserID != ownerID || entry.VehicleID != vehicleID || entry.RowVersion != version {
		return store.Entry{}, store.ErrConflict
	}
	delete(f.entries, entryID)
	return entry, nil
}

func (f *fakeFuelEntries) ListStatsInputs(
	_ context.Context, ownerID, vehicleID uuid.UUID, _, _ time.Time,
) ([]store.StatsInput, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	inputs := make([]store.StatsInput, 0, len(f.entries))
	for _, entry := range f.entries {
		if entry.UserID != ownerID || entry.VehicleID != vehicleID {
			continue
		}
		inputs = append(inputs, store.StatsInput{
			ID: entry.ID, EpochID: uuid.Nil, OccurredAt: entry.OccurredAt,
			FillStatus: entry.FillStatus, VehicleMode: entry.VehicleMode,
			DistanceInput: entry.DistanceInput, DistanceUnit: entry.DistanceUnit,
			Volume: entry.Volume, VolumeUnit: entry.VolumeUnit,
		})
	}
	return inputs, nil
}

func (f *fakeFuelEntries) GetVehicleEntryContext(context.Context, uuid.UUID, uuid.UUID) (store.EntryContext, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return store.EntryContext{Mode: "odometer", EpochID: f.epoch}, nil
}

func (f *fakeFuelEntries) GetEntryEpoch(_ context.Context, ownerID, entryID uuid.UUID) (uuid.UUID, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	entry, ok := f.entries[entryID]
	if !ok || entry.UserID != ownerID {
		return uuid.Nil, store.ErrNotFound
	}
	return f.epoch, nil
}

func entryFromInput(input store.EntryInput, version int64) store.Entry {
	return store.Entry{
		ID: input.ID, UserID: input.UserID, VehicleID: input.VehicleID,
		OccurredAt: input.OccurredAt, FillStatus: input.FillStatus,
		VehicleMode: input.VehicleMode, DistanceInput: input.DistanceInput,
		DistanceUnit: input.DistanceUnit, Volume: input.Volume,
		VolumeUnit: input.VolumeUnit, UnitPrice: input.UnitPrice,
		Currency: input.Currency, Notes: input.Notes, RowVersion: version,
	}
}
