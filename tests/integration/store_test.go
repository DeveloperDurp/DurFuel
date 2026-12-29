package integration

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"gitlab.com/fueltracker/fueltracker/internal/fuelentry"
	"gitlab.com/fueltracker/fueltracker/internal/httpserver"
	"gitlab.com/fueltracker/fueltracker/internal/security"
	"gitlab.com/fueltracker/fueltracker/internal/store"
)

func TestStore_adapters_cover_named_queries_and_ownership(t *testing.T) {
	f := newStoreFixture(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Microsecond)

	vehicle := f.createVehicle(t, "Truck")
	owned, err := f.pool.GetVehicle(ctx, f.owner, f.vehicle)
	require.NoError(t, err)
	require.Equal(t, vehicle.ID, owned.ID)
	require.Equal(t, vehicle.UserID, owned.UserID)
	_, err = f.pool.GetVehicle(ctx, f.other, f.vehicle)
	require.ErrorIs(t, err, store.ErrNotFound)
	vehicles, err := f.pool.ListVehicleProfiles(ctx, f.owner, false)
	require.NoError(t, err)
	require.Len(t, vehicles, 1)
	vehicle.Nickname = "Updated Truck"
	saved, err := f.pool.UpdateVehicleProfile(ctx, vehicle, vehicle.RowVersion, nil)
	require.NoError(t, err)
	require.Equal(t, "Updated Truck", saved.Nickname)
	require.Equal(t, vehicle.RowVersion+1, saved.RowVersion)

	entry := store.EntryInput{ID: uuid.New(), UserID: f.owner, VehicleID: f.vehicle, OccurredAt: now, FillStatus: "full", VehicleMode: "odometer", DistanceInput: new("100"), DistanceUnit: new("km"), Volume: new("10"), VolumeUnit: new("l"), UnitPrice: new("1.50"), Currency: new("USD"), Notes: new("first")}
	created, err := f.pool.CreateEntry(ctx, entry)
	require.NoError(t, err)
	_, err = f.pool.GetEntry(ctx, f.other, created.ID)
	require.ErrorIs(t, err, store.ErrNotFound)
	foreign := entry
	foreign.UserID = f.other
	_, err = f.pool.UpdateEntryAndGet(ctx, foreign, created.RowVersion)
	require.ErrorIs(t, err, store.ErrNotFound)
	_, err = f.pool.DeleteEntryAndGet(ctx, f.other, f.vehicle, created.ID, created.RowVersion)
	require.ErrorIs(t, err, store.ErrNotFound)
	entry.Notes = new("updated")
	updated, err := f.pool.UpdateEntryAndGet(ctx, entry, created.RowVersion)
	require.NoError(t, err)
	require.Equal(t, entry.Notes, updated.Notes)
	require.Equal(t, created.RowVersion+1, updated.RowVersion)
	_, err = f.pool.DeleteEntryAndGet(ctx, f.owner, f.vehicle, created.ID, updated.RowVersion)
	require.NoError(t, err)
	_, err = f.pool.GetEntry(ctx, f.owner, created.ID)
	require.ErrorIs(t, err, store.ErrNotFound)

	batch, err := f.pool.CreateImportBatch(ctx, store.ImportBatch{ID: uuid.New(), UserID: f.owner, Filename: "fuel.csv", Status: "pending", ExpiresAt: &now})
	require.NoError(t, err)
	pending, err := f.pool.GetImportBatch(ctx, f.owner, batch.ID)
	require.NoError(t, err)
	require.Equal(t, "pending", pending.Status)
	row, err := f.pool.AddImportRow(ctx, f.owner, store.ImportRow{ID: uuid.New(), BatchID: batch.ID, RowNumber: 1, RawData: []byte(`{"name":"Truck"}`), Status: "accepted"})
	require.NoError(t, err)
	require.Equal(t, batch.ID, row.BatchID)
	require.Equal(t, "accepted", row.Status)
	require.JSONEq(t, `{"name":"Truck"}`, string(row.RawData))
	require.NoError(t, f.pool.UpdateImportBatch(ctx, f.owner, batch.ID, "completed", &now, batch.RowVersion))
	completed, err := f.pool.GetImportBatch(ctx, f.owner, batch.ID)
	require.NoError(t, err)
	require.Equal(t, "completed", completed.Status)

	request := security.IdempotencyRequest{Principal: f.owner.String(), Operation: "create", Key: "request-1"}
	claim, claimed, err := f.pool.ClaimIdempotency(ctx, request, [32]byte{}, now, now.Add(time.Hour))
	require.NoError(t, err)
	require.True(t, claimed)
	require.NoError(t, f.pool.CompleteIdempotency(ctx, request, claim.ID, security.IdempotencyResponse{
		Status: http.StatusCreated, Body: []byte(`{"id":"1"}`),
	}, now))
	stored, claimed, err := f.pool.ClaimIdempotency(ctx, request, [32]byte{}, now, now.Add(time.Hour))
	require.NoError(t, err)
	require.False(t, claimed)
	require.True(t, stored.Complete)
	require.Equal(t, http.StatusCreated, stored.Response.Status)
	require.JSONEq(t, `{"id":"1"}`, string(stored.Response.Body))
	require.NoError(t, f.pool.DeleteExpiredIdempotency(ctx, now.Add(2*time.Hour)))
	var count int
	require.NoError(t, f.pool.Pool().QueryRow(ctx, "SELECT count(*) FROM idempotency_responses WHERE user_id=$1", f.owner).Scan(&count))
	require.Zero(t, count)

	audit, err := f.pool.CreateAudit(ctx, store.AuditEvent{ID: uuid.New(), UserID: &f.owner, Action: "create", EntityType: "vehicle", EntityID: &f.vehicle, OccurredAt: now, Metadata: []byte(`{"ok":true}`)})
	require.NoError(t, err)
	require.NoError(t, f.pool.Pool().QueryRow(ctx, "SELECT count(*) FROM audit_events WHERE user_id=$1 AND id=$2", f.owner, audit.ID).Scan(&count))
	require.Equal(t, 1, count)
}

func TestStore_entries_cursor_rollback_deadline_and_concurrency(t *testing.T) {
	f := newStoreFixture(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Microsecond)
	vehicle := f.createVehicle(t, "Truck")
	first := createEntry(t, f.pool, f.owner, f.vehicle, now.Add(-time.Hour))
	second := createEntry(t, f.pool, f.owner, f.vehicle, now)
	page, err := f.pool.ListEntries(ctx, f.owner, f.vehicle, nil, 1)
	require.NoError(t, err)
	require.Equal(t, second.ID, page[0].ID)
	next, err := f.pool.ListEntries(ctx, f.owner, f.vehicle, &store.Cursor{OccurredAt: page[0].OccurredAt, ID: page[0].ID}, 1)
	require.NoError(t, err)
	require.Equal(t, first.ID, next[0].ID)
	stats, err := f.pool.ListStatsInputs(ctx, f.owner, f.vehicle, now.Add(-2*time.Hour), now.Add(time.Hour))
	require.NoError(t, err)
	require.Len(t, stats, 2)

	require.Equal(t, uuid.Nil, stats[0].EpochID)
	rollback := errors.New("force rollback")
	err = f.pool.InTransaction(ctx, func(txctx context.Context, tx *store.Store) error {
		vehicle.Nickname = "rolled back"
		_, updateErr := tx.UpdateVehicleProfile(txctx, vehicle, vehicle.RowVersion, nil)
		if updateErr != nil {
			return updateErr
		}
		return rollback
	})
	require.ErrorIs(t, err, rollback)
	unchanged, err := f.pool.GetVehicleProfile(ctx, f.owner, vehicle.ID)
	require.NoError(t, err)
	require.Equal(t, "Truck", unchanged.Nickname)

	cancelled, abort := context.WithCancel(ctx)
	defer abort()
	err = f.pool.InTransaction(cancelled, func(context.Context, *store.Store) error {
		abort()
		return rollback
	})
	require.ErrorIs(t, err, rollback)
	require.ErrorIs(t, err, context.Canceled)

	deadline, cancel := context.WithTimeout(ctx, time.Nanosecond)
	defer cancel()
	_, err = f.pool.GetEntry(deadline, f.owner, first.ID)
	require.ErrorIs(t, err, context.DeadlineExceeded)

	var group sync.WaitGroup
	errs := make(chan error, 2)
	group.Add(2)
	for range 2 {
		go func() {
			defer group.Done()
			errs <- f.pool.InTransaction(ctx, func(txctx context.Context, tx *store.Store) error {
				_, e := tx.CreateAudit(txctx, store.AuditEvent{ID: uuid.New(), UserID: &f.owner, Action: "concurrent", EntityType: "entry", EntityID: &first.ID, OccurredAt: time.Now().UTC(), Metadata: []byte(`{}`)})
				return e
			})
		}()
	}
	group.Wait()
	close(errs)
	for transactionErr := range errs {
		require.NoError(t, transactionErr)
	}
}

func TestStore_readiness_and_pool_close_use_live_database(t *testing.T) {
	f := newStoreFixture(t)
	ready := httpserver.RoutesWithAPIAndWeb(nil, nil, func(ctx context.Context) error { return store.Ready(ctx, f.pool.Pool()) })
	response := httptest.NewRecorder()
	ready.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/health/ready", nil))
	require.Equal(t, http.StatusOK, response.Code)
	require.NoError(t, f.shutdown())
	f.pool.Pool().Close()
	response = httptest.NewRecorder()
	ready.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/health/ready", nil))
	require.NotEqual(t, http.StatusOK, response.Code)
}

func createEntry(t *testing.T, s *store.Store, owner, vehicle uuid.UUID, occurredAt time.Time) store.Entry {
	t.Helper()
	entry, err := s.CreateEntry(context.Background(), store.EntryInput{ID: uuid.New(), UserID: owner, VehicleID: vehicle, OccurredAt: occurredAt, FillStatus: "full", VehicleMode: "odometer", DistanceInput: new("100"), DistanceUnit: new("km"), Volume: new("10"), VolumeUnit: new("l"), UnitPrice: new("1"), Currency: new("USD")})
	require.NoError(t, err)
	return entry
}

func TestHistoryFiltersBeforePagination(t *testing.T) {
	f := newStoreFixture(t)
	ctx := t.Context()
	now := time.Now().UTC().Truncate(time.Microsecond)
	f.createVehicle(t, "Truck")
	for i := range 3 {
		status := "full"
		if i == 2 {
			status = "partial"
		}
		_, err := f.pool.CreateEntry(ctx, store.EntryInput{ID: uuid.New(), UserID: f.owner, VehicleID: f.vehicle, OccurredAt: now.Add(time.Duration(i) * time.Hour), FillStatus: status, VehicleMode: "odometer", DistanceInput: new("100"), DistanceUnit: new("km"), Volume: new("10"), VolumeUnit: new("l"), Tags: []string{"commute"}})
		require.NoError(t, err)
	}
	service := fuelentry.NewService(f.pool, time.Now)
	filter := store.EntryFilter{Status: "full", Mode: "odometer", Tag: "COMMUTE"}
	first, err := service.ListFiltered(ctx, f.owner, f.vehicle, filter, nil, 1)
	require.NoError(t, err)
	require.Len(t, first.Entries, 1)
	require.True(t, first.Entries[0].OccurredAt.Equal(now.Add(time.Hour)))
	require.NotNil(t, first.NextCursor)
	next, err := service.ListFiltered(ctx, f.owner, f.vehicle, filter, first.NextCursor, 1)
	require.NoError(t, err)
	require.Len(t, next.Entries, 1)
	require.True(t, next.Entries[0].OccurredAt.Equal(now))
	filter.Mode = "trip"
	excluded, err := service.ListFiltered(ctx, f.owner, f.vehicle, filter, nil, 1)
	require.NoError(t, err)
	require.Empty(t, excluded.Entries)
}
