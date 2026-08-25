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

	"gitlab.com/fueltracker/fueltracker/internal/httpserver"
	"gitlab.com/fueltracker/fueltracker/internal/store"
)

func TestStore_adapters_cover_named_queries_and_ownership(t *testing.T) {
	f := newStoreFixture(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Microsecond)

	user, err := f.pool.GetUser(ctx, f.owner)
	require.NoError(t, err)
	require.Equal(t, "one@example.com", user.Email)
	_, err = f.pool.GetUserByEmail(ctx, user.Email)
	require.NoError(t, err)
	createdUser, err := f.pool.CreateUser(ctx, store.User{ID: uuid.New(), Email: "created@example.com", PasswordHash: "hash"})
	require.NoError(t, err)
	require.Equal(t, "created@example.com", createdUser.Email)
	_, err = f.pool.GetVehicle(ctx, f.other, f.vehicle)
	require.ErrorIs(t, err, store.ErrNotFound)

	token, err := f.pool.CreateToken(ctx, store.Token{ID: uuid.New(), UserID: f.owner, Hash: []byte("token-hash"), Name: "automation"})
	require.NoError(t, err)
	_, err = f.pool.GetToken(ctx, f.owner, token.ID)
	require.NoError(t, err)
	_, err = f.pool.GetToken(ctx, f.other, token.ID)
	require.ErrorIs(t, err, store.ErrNotFound)
	require.NoError(t, f.pool.RevokeToken(ctx, f.owner, token.ID, token.RowVersion, token.CreatedAt.Add(time.Second)))

	session, err := f.pool.CreateSession(ctx, store.Session{ID: uuid.New(), UserID: f.owner, Hash: []byte("session-hash"), ExpiresAt: now.Add(time.Hour)})
	require.NoError(t, err)
	_, err = f.pool.GetActiveSession(ctx, f.owner, session.ID, now)
	require.NoError(t, err)
	_, err = f.pool.GetActiveSession(ctx, f.other, session.ID, now)
	require.ErrorIs(t, err, store.ErrNotFound)
	require.NoError(t, f.pool.RevokeSession(ctx, f.owner, session.ID, session.RowVersion, session.CreatedAt.Add(time.Second)))

	vehicle, err := f.pool.CreateVehicle(ctx, store.Vehicle{ID: f.vehicle, UserID: f.owner, Name: "Truck", Mode: "odometer"})
	require.NoError(t, err)
	vehicles, err := f.pool.ListVehicles(ctx, f.owner, 10)
	require.NoError(t, err)
	require.Len(t, vehicles, 1)
	require.NoError(t, f.pool.UpdateVehicle(ctx, f.owner, vehicle.ID, "Updated Truck", nil, vehicle.RowVersion))

	entry := store.EntryInput{ID: uuid.New(), UserID: f.owner, VehicleID: f.vehicle, OccurredAt: now, FillStatus: "full", VehicleMode: "odometer", DistanceInput: stringValue("100"), DistanceUnit: stringValue("km"), Volume: stringValue("10"), VolumeUnit: stringValue("l"), UnitPrice: stringValue("1.50"), Currency: stringValue("USD"), Notes: stringValue("first")}
	created, err := f.pool.CreateEntry(ctx, entry)
	require.NoError(t, err)
	_, err = f.pool.GetEntry(ctx, f.other, created.ID)
	require.ErrorIs(t, err, store.ErrNotFound)
	require.ErrorIs(t, f.pool.UpdateEntry(ctx, store.EntryInput{ID: created.ID, UserID: f.other, VehicleID: f.vehicle, OccurredAt: now, Notes: stringValue("foreign")}, created.RowVersion), store.ErrNotFound)
	require.ErrorIs(t, f.pool.DeleteEntry(ctx, f.other, f.vehicle, created.ID, created.RowVersion), store.ErrNotFound)
	require.NoError(t, f.pool.UpdateEntry(ctx, entryWithNotes(entry, "updated"), created.RowVersion))
	require.NoError(t, f.pool.DeleteEntry(ctx, f.owner, f.vehicle, created.ID, created.RowVersion+1))

	batch, err := f.pool.CreateImportBatch(ctx, store.ImportBatch{ID: uuid.New(), UserID: f.owner, Filename: "fuel.csv", Status: "pending", ExpiresAt: &now})
	require.NoError(t, err)
	require.NoError(t, func() error { _, e := f.pool.GetImportBatch(ctx, f.owner, batch.ID); return e }())
	_, err = f.pool.AddImportRow(ctx, f.owner, store.ImportRow{ID: uuid.New(), BatchID: batch.ID, RowNumber: 1, RawData: []byte(`{"name":"Truck"}`), Status: "accepted"})
	require.NoError(t, err)
	require.NoError(t, f.pool.UpdateImportBatch(ctx, f.owner, batch.ID, "completed", &now, batch.RowVersion))

	response, err := f.pool.PutIdempotency(ctx, store.IdempotencyResponse{ID: uuid.New(), UserID: f.owner, Key: "request-1", RequestHash: []byte("hash"), StatusCode: 201, Body: []byte(`{"id":"1"}`), ExpiresAt: now.Add(time.Hour)})
	require.NoError(t, err)
	_, err = f.pool.GetIdempotency(ctx, f.owner, response.Key, now)
	require.NoError(t, err)
	require.NoError(t, f.pool.DeleteExpiredIdempotency(ctx, now.Add(2*time.Hour)))

	_, err = f.pool.UpsertRateLimit(ctx, store.RateLimitWindow{ID: uuid.New(), SubjectKey: "owner", StartedAt: now})
	require.NoError(t, err)
	audit, err := f.pool.CreateAudit(ctx, store.AuditEvent{ID: uuid.New(), UserID: &f.owner, Action: "create", EntityType: "vehicle", EntityID: &f.vehicle, OccurredAt: now, Metadata: []byte(`{"ok":true}`)})
	require.NoError(t, err)
	audits, err := f.pool.ListAudits(ctx, f.owner, nil, 10)
	require.NoError(t, err)
	require.Contains(t, auditIDs(audits), audit.ID)
}

func TestStore_entries_cursor_rollback_deadline_and_concurrency(t *testing.T) {
	f := newStoreFixture(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Microsecond)
	_, err := f.pool.CreateVehicle(ctx, store.Vehicle{ID: f.vehicle, UserID: f.owner, Name: "Truck", Mode: "odometer"})
	require.NoError(t, err)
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

	rollbackID := uuid.New()
	require.Error(t, f.pool.InTransaction(ctx, func(txctx context.Context, tx *store.Store) error {
		_, e := tx.CreateVehicle(txctx, store.Vehicle{ID: rollbackID, UserID: f.owner, Name: "rolled back", Mode: "odometer"})
		return errors.Join(e, errors.New("force rollback"))
	}))
	_, err = f.pool.GetVehicle(ctx, f.owner, rollbackID)
	require.ErrorIs(t, err, store.ErrNotFound)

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
	ready := httpserver.Routes(func(ctx context.Context) error { return store.Ready(ctx, f.pool.Pool()) })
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
	entry, err := s.CreateEntry(context.Background(), store.EntryInput{ID: uuid.New(), UserID: owner, VehicleID: vehicle, OccurredAt: occurredAt, FillStatus: "full", VehicleMode: "odometer", DistanceInput: stringValue("100"), DistanceUnit: stringValue("km"), Volume: stringValue("10"), VolumeUnit: stringValue("l"), UnitPrice: stringValue("1"), Currency: stringValue("USD")})
	require.NoError(t, err)
	return entry
}

func entryWithNotes(entry store.EntryInput, notes string) store.EntryInput {
	entry.Notes = stringValue(notes)
	return entry
}
func stringValue(value string) *string { return &value }
func auditIDs(events []store.AuditEvent) []uuid.UUID {
	ids := make([]uuid.UUID, 0, len(events))
	for _, event := range events {
		ids = append(ids, event.ID)
	}
	return ids
}
