package main

import (
	"context"
	"sort"
	"strings"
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

func (f *fakeFuelEntries) CreateEntryTransactional(_ context.Context, input store.EntryInput) (store.Entry, error) {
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

func (f *fakeFuelEntries) UpdateEntryTransactional(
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

func (f *fakeFuelEntries) DeleteEntryTransactional(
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
			ID: entry.ID, VehicleID: entry.VehicleID, EpochID: uuid.Nil, OccurredAt: entry.OccurredAt,
			FillStatus: entry.FillStatus, VehicleMode: entry.VehicleMode,
			DistanceInput: entry.DistanceInput, DistanceUnit: entry.DistanceUnit,
			Volume: entry.Volume, VolumeUnit: entry.VolumeUnit, UnitPrice: entry.UnitPrice, Currency: entry.Currency,
		})
	}
	return inputs, nil
}

func (f *fakeFuelEntries) ListActiveVehicleEntries(
	_ context.Context, ownerID uuid.UUID,
) ([]store.DashboardEntry, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	result := make([]store.DashboardEntry, 0, len(f.entries))
	for _, entry := range f.entries {
		if entry.UserID != ownerID {
			continue
		}
		result = append(result, store.DashboardEntry{
			StatsInput: store.StatsInput{
				ID: entry.ID, VehicleID: entry.VehicleID, EpochID: f.epoch,
				OccurredAt: entry.OccurredAt, FillStatus: entry.FillStatus,
				VehicleMode: entry.VehicleMode, DistanceInput: entry.DistanceInput,
				DistanceUnit: entry.DistanceUnit, Volume: entry.Volume,
				VolumeUnit: entry.VolumeUnit, UnitPrice: entry.UnitPrice,
				Currency: entry.Currency,
			},
			VehicleID: entry.VehicleID,
		})
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].VehicleID != result[j].VehicleID {
			return result[i].VehicleID.String() < result[j].VehicleID.String()
		}
		if result[i].OccurredAt.Equal(result[j].OccurredAt) {
			return result[i].ID.String() < result[j].ID.String()
		}
		return result[i].OccurredAt.Before(result[j].OccurredAt)
	})
	return result, nil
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

func (f *fakeFuelEntries) ListEntriesByTag(
	ctx context.Context, ownerID, vehicleID uuid.UUID, tag string, cursor *store.Cursor, limit int32,
) ([]store.Entry, error) {
	return f.ListFilteredEntries(ctx, ownerID, vehicleID, store.EntryFilter{Tag: tag}, cursor, limit)
}

func (f *fakeFuelEntries) ListFilteredEntries(
	_ context.Context, ownerID, vehicleID uuid.UUID, filter store.EntryFilter, cursor *store.Cursor, limit int32,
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
		if filter.Status != "" && filter.Status != entry.FillStatus ||
			filter.Mode != "" && filter.Mode != entry.VehicleMode {
			continue
		}
		if filter.Tag != "" && !entryHasTag(entry.Tags, filter.Tag) {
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

func (f *fakeFuelEntries) ListUserTags(_ context.Context, ownerID uuid.UUID) ([]store.Tag, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	seen := make(map[string]store.Tag)
	for _, entry := range f.entries {
		if entry.UserID != ownerID {
			continue
		}
		for _, name := range entry.Tags {
			key := strings.ToLower(name)
			if _, ok := seen[key]; !ok {
				seen[key] = store.Tag{ID: uuid.New(), UserID: ownerID, Name: name}
			}
		}
	}
	return sortedFakeTags(seen), nil
}

func (f *fakeFuelEntries) ListVehicleTags(_ context.Context, ownerID, vehicleID uuid.UUID) ([]store.Tag, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	seen := make(map[string]store.Tag)
	for _, entry := range f.entries {
		if entry.UserID != ownerID || entry.VehicleID != vehicleID {
			continue
		}
		for _, name := range entry.Tags {
			key := strings.ToLower(name)
			if _, ok := seen[key]; !ok {
				seen[key] = store.Tag{ID: uuid.New(), UserID: ownerID, Name: name}
			}
		}
	}
	return sortedFakeTags(seen), nil
}

func entryHasTag(tags []string, target string) bool {
	for _, tag := range tags {
		if strings.EqualFold(tag, target) {
			return true
		}
	}
	return false
}

func sortedFakeTags(seen map[string]store.Tag) []store.Tag {
	result := make([]store.Tag, 0, len(seen))
	for _, tag := range seen {
		result = append(result, tag)
	}
	sort.Slice(result, func(left, right int) bool {
		return strings.ToLower(result[left].Name) < strings.ToLower(result[right].Name)
	})
	return result
}

func entryFromInput(input store.EntryInput, version int64) store.Entry {
	tags := make([]string, len(input.Tags))
	copy(tags, input.Tags)
	sort.Slice(tags, func(left, right int) bool {
		return strings.ToLower(tags[left]) < strings.ToLower(tags[right])
	})
	return store.Entry{
		ID: input.ID, UserID: input.UserID, VehicleID: input.VehicleID,
		OccurredAt: input.OccurredAt, FillStatus: input.FillStatus,
		VehicleMode: input.VehicleMode, DistanceInput: input.DistanceInput,
		DistanceUnit: input.DistanceUnit, Volume: input.Volume,
		VolumeUnit: input.VolumeUnit, UnitPrice: input.UnitPrice,
		Currency: input.Currency, Notes: input.Notes, Tags: tags, RowVersion: version,
	}
}

func seedDashboardEntries(f *fakeFuelEntries, owner, commuterID, vanID uuid.UUID) {
	str := func(value string) *string { return &value }
	f.mu.Lock()
	defer f.mu.Unlock()
	samples := []store.Entry{
		{
			ID: uuid.MustParse("00000000-0000-0000-0000-000000000101"), UserID: owner, VehicleID: commuterID,
			OccurredAt: time.Date(2026, 8, 10, 9, 15, 0, 0, time.UTC), FillStatus: "full", VehicleMode: "odometer",
			DistanceInput: str("28100"), DistanceUnit: str("mi"), Volume: str("12.00"), VolumeUnit: str("gal_us"),
			UnitPrice: str("3.45"), Currency: str("USD"), RowVersion: 1,
		},
		{
			ID: uuid.MustParse("00000000-0000-0000-0000-000000000102"), UserID: owner, VehicleID: commuterID,
			OccurredAt: time.Date(2026, 8, 17, 14, 30, 0, 0, time.UTC), FillStatus: "partial", VehicleMode: "odometer",
			DistanceInput: str("28260"), DistanceUnit: str("mi"), Volume: str("5.00"), VolumeUnit: str("gal_us"),
			UnitPrice: str("3.52"), Currency: str("USD"), RowVersion: 1,
		},
		{
			ID: uuid.MustParse("00000000-0000-0000-0000-000000000103"), UserID: owner, VehicleID: commuterID,
			OccurredAt: time.Date(2026, 8, 24, 8, 45, 0, 0, time.UTC), FillStatus: "full", VehicleMode: "odometer",
			DistanceInput: str("28420"), DistanceUnit: str("mi"), Volume: str("6.50"), VolumeUnit: str("gal_us"),
			UnitPrice: str("3.49"), Currency: str("USD"), RowVersion: 1,
		},
		{
			ID: uuid.MustParse("00000000-0000-0000-0000-000000000104"), UserID: owner, VehicleID: vanID,
			OccurredAt: time.Date(2026, 8, 22, 16, 20, 0, 0, time.UTC), FillStatus: "full", VehicleMode: "trip",
			DistanceInput: str("420"), DistanceUnit: str("km"), Volume: str("35.00"), VolumeUnit: str("l"),
			UnitPrice: str("1.82"), Currency: str("EUR"), RowVersion: 1,
		},
	}
	for _, sample := range samples {
		f.entries[sample.ID] = sample
	}
}

func seedLongNicknameEntry(f *fakeFuelEntries, owner, vehicleID uuid.UUID) {
	str := func(value string) *string { return &value }
	f.mu.Lock()
	defer f.mu.Unlock()
	id := uuid.MustParse("00000000-0000-0000-0000-000000000105")
	f.entries[id] = store.Entry{
		ID: id, UserID: owner, VehicleID: vehicleID,
		OccurredAt: time.Date(2026, 8, 25, 10, 0, 0, 0, time.UTC), FillStatus: "full", VehicleMode: "odometer",
		DistanceInput: str("15000"), DistanceUnit: str("mi"), Volume: str("10.00"), VolumeUnit: str("gal_us"),
		UnitPrice: str("3.65"), Currency: str("USD"), RowVersion: 1,
	}
}

func (f *fakeFuelEntries) CreateEntryRolloverTransactional(
	context.Context, store.EntryInput, string, time.Time,
) (store.Entry, error) {
	return store.Entry{}, store.ErrNotFound
}
