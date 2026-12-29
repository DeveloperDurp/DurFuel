package fuelentry

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"gitlab.com/fueltracker/fueltracker/internal/store"
)

func TestParseTagInput_normalizes_and_deduplicates(t *testing.T) {
	tags, err := ParseTagInput("  highway , work, Highway , , road trip , ")
	require.NoError(t, err)
	require.Equal(t, []string{"highway", "work", "road trip"}, tags)

	empty, err := ParseTagInput(" , ,  ")
	require.NoError(t, err)
	require.Nil(t, empty)
}

func TestNormalizeTags_rejects_invalid_values(t *testing.T) {
	cases := []struct {
		name string
		tags []string
	}{
		{name: "blank tag", tags: []string{"   "}},
		{name: "pipe delimiter", tags: []string{"bad|tag"}},
		{name: "comma delimiter", tags: []string{"bad,tag"}},
		{name: "control char", tags: []string{"bad\ntag"}},
		{name: "overlong", tags: []string{strings.Repeat("a", MaxTagLength+1)}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := NormalizeTags(tc.tags)
			require.ErrorIs(t, err, ErrInvalidTag)
		})
	}

	tooMany := make([]string, MaxTagsPerEntry+1)
	for i := range tooMany {
		tooMany[i] = "tag-" + string(rune('a'+i))
	}
	_, err := NormalizeTags(tooMany)
	require.ErrorIs(t, err, ErrInvalidTag)
}

func TestService_create_and_listByTag_with_tags(t *testing.T) {
	ownerID, vehicleID := uuid.New(), uuid.New()
	repo := &memoryRepository{}
	service := NewService(repo, fixedFuelEntryClock)

	// Invalid tag fails before reaching persistence.
	_, err := service.Create(context.Background(), ownerID, vehicleID, Input{
		OccurredAt: time.Date(2026, 8, 20, 12, 0, 0, 0, time.UTC),
		FillStatus: "full", VehicleMode: "odometer",
		Distance: "100", DistanceUnit: "km", Volume: "10", VolumeUnit: "l",
		Tags: []string{"bad|pipe"},
	})
	require.ErrorIs(t, err, ErrInvalidTag)
	require.Empty(t, repo.entries)

	// Valid full and missed entries persist normalized tags.
	created, err := service.Create(context.Background(), ownerID, vehicleID, Input{
		OccurredAt: time.Date(2026, 8, 20, 12, 0, 0, 0, time.UTC),
		FillStatus: "full", VehicleMode: "odometer",
		Distance: "100", DistanceUnit: "km", Volume: "10", VolumeUnit: "l",
		Tags: []string{" Highway ", "work", "highway"},
	})
	require.NoError(t, err)
	require.Equal(t, []string{"Highway", "work"}, created.Tags)

	missed, err := service.Create(context.Background(), ownerID, vehicleID, Input{
		OccurredAt: time.Date(2026, 8, 21, 12, 0, 0, 0, time.UTC),
		FillStatus: "missed", VehicleMode: "odometer",
		Distance: "150", DistanceUnit: "km",
		Tags: []string{"vacation"},
	})
	require.NoError(t, err)
	require.Equal(t, []string{"vacation"}, missed.Tags)

	// ListByTag filters case-insensitively before pagination.
	page, err := service.ListByTag(context.Background(), ownerID, vehicleID, "highway", nil, 10)
	require.NoError(t, err)
	require.Len(t, page.Entries, 1)
	require.Equal(t, created.ID, page.Entries[0].ID)

	// Invalid filter tag returns ErrInvalidTag.
	_, err = service.ListByTag(context.Background(), ownerID, vehicleID, "bad|tag", nil, 10)
	require.ErrorIs(t, err, ErrInvalidTag)
}

type memoryRepository struct {
	entries                       []store.Entry
	historyReads, duplicateChecks int
	duplicate                     bool
}

func (r *memoryRepository) DuplicateExists(context.Context, uuid.UUID, uuid.UUID, time.Time) (bool, error) {
	r.duplicateChecks++
	return r.duplicate, nil
}

func (r *memoryRepository) CreateEntryTransactional(_ context.Context, input store.EntryInput) (store.Entry, error) {
	entry := store.Entry{
		ID: input.ID, UserID: input.UserID, VehicleID: input.VehicleID,
		OccurredAt: input.OccurredAt, FillStatus: input.FillStatus, VehicleMode: input.VehicleMode,
		DistanceInput: input.DistanceInput, DistanceUnit: input.DistanceUnit,
		Volume: input.Volume, VolumeUnit: input.VolumeUnit,
		UnitPrice: input.UnitPrice, Currency: input.Currency,
		Notes: input.Notes, Tags: input.Tags, RowVersion: 1,
	}
	r.entries = append(r.entries, entry)
	return entry, nil
}

func (r *memoryRepository) GetEntry(_ context.Context, ownerID, entryID uuid.UUID) (store.Entry, error) {
	for _, entry := range r.entries {
		if entry.UserID == ownerID && entry.ID == entryID {
			return entry, nil
		}
	}
	return store.Entry{}, store.ErrNotFound
}

func (r *memoryRepository) ListEntriesByTag(_ context.Context, ownerID, vehicleID uuid.UUID, tag string, _ *store.Cursor, limit int32) ([]store.Entry, error) {
	result := make([]store.Entry, 0, len(r.entries))
	for _, entry := range r.entries {
		if entry.UserID == ownerID && entry.VehicleID == vehicleID && (tag == "" || slices.ContainsFunc(entry.Tags, func(item string) bool { return strings.EqualFold(item, tag) })) {
			result = append(result, entry)
			if len(result) == int(limit) {
				break
			}
		}
	}
	return result, nil
}

func (r *memoryRepository) UpdateEntryTransactional(context.Context, store.EntryInput, int64) (store.Entry, error) {
	return store.Entry{}, store.ErrNotFound
}

func (r *memoryRepository) DeleteEntryTransactional(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, int64) (store.Entry, error) {
	return store.Entry{}, store.ErrNotFound
}

func (r *memoryRepository) ListStatsInputs(context.Context, uuid.UUID, uuid.UUID, time.Time, time.Time) ([]store.StatsInput, error) {
	r.historyReads++
	return nil, nil
}

func (r *memoryRepository) GetVehicleEntryContext(context.Context, uuid.UUID, uuid.UUID) (store.EntryContext, error) {
	return store.EntryContext{Mode: "odometer"}, nil
}

func (r *memoryRepository) GetEntryEpoch(context.Context, uuid.UUID, uuid.UUID) (uuid.UUID, error) {
	return uuid.Nil, nil
}

func (r *memoryRepository) ListUserTags(context.Context, uuid.UUID) ([]store.Tag, error) {
	return nil, nil
}

func (r *memoryRepository) ListVehicleTags(context.Context, uuid.UUID, uuid.UUID) ([]store.Tag, error) {
	return nil, nil
}

func (r *memoryRepository) CreateEntryRolloverTransactional(
	context.Context, store.EntryInput, string, time.Time,
) (store.Entry, error) {
	return store.Entry{}, store.ErrNotFound
}
