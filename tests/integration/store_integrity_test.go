package integration

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/require"

	"gitlab.com/fueltracker/fueltracker/internal/account"
	"gitlab.com/fueltracker/fueltracker/internal/auth"
	"gitlab.com/fueltracker/fueltracker/internal/csvio"
	"gitlab.com/fueltracker/fueltracker/internal/exporter"
	"gitlab.com/fueltracker/fueltracker/internal/importer"
	"gitlab.com/fueltracker/fueltracker/internal/security"
	"gitlab.com/fueltracker/fueltracker/internal/store"
	"gitlab.com/fueltracker/fueltracker/internal/vehicle"
)

func TestStoreIntegrityIdempotency(t *testing.T) {
	f := newStoreFixture(t)
	ctx := t.Context()
	clock := &fixedImportClock{now: time.Unix(100, 0).UTC()}
	s := security.NewIdempotencyService(f.pool, clock)
	r := security.IdempotencyRequest{Principal: f.owner.String(), Operation: "create", Key: "key", Body: []byte(`{}`)}
	first, err := s.Claim(ctx, r)
	require.NoError(t, err)
	require.True(t, first.Owner)
	response := security.IdempotencyResponse{Status: http.StatusCreated, Body: []byte(`{"old":true}`), Headers: http.Header{"Location": {"/old"}}}
	require.NoError(t, s.Complete(ctx, first, response))
	clock.now = clock.now.Add(24 * time.Hour)
	r.Body = []byte(`{"new":true}`)
	second, err := s.Claim(ctx, r)
	require.NoError(t, err)
	require.True(t, second.Owner)
	_, err = s.Claim(ctx, r)
	require.ErrorIs(t, err, security.ErrIdempotencyInFlight)
	clock.now = clock.now.Add(24 * time.Hour)
	require.ErrorIs(t, s.Complete(ctx, second, response), store.ErrNotFound)
	third, err := s.Claim(ctx, r)
	require.NoError(t, err)
	require.True(t, third.Owner)
	require.ErrorIs(t, s.Complete(ctx, second, response), store.ErrNotFound)
	response.Body = []byte(`{"new":true}`)
	response.Headers = http.Header{}
	require.NoError(t, s.Complete(ctx, third, response))
	replay, err := s.Claim(ctx, r)
	require.NoError(t, err)
	require.Equal(t, response, replay.Replay)
	clock.now = clock.now.Add(24 * time.Hour)
	require.NoError(t, s.Cleanup(ctx))
	var count int
	require.NoError(t, f.pool.Pool().QueryRow(ctx, "SELECT count(*) FROM idempotency_responses").Scan(&count))
	require.Zero(t, count)
}

func TestStoreIntegrityAuth(t *testing.T) {
	f := newStoreFixture(t)
	ctx := t.Context()
	now := time.Unix(100, 0).UTC()
	repos := f.pool.AccountRepositories()
	id := auth.UserID(f.owner.String())
	digest := [32]byte{1}
	require.NoError(t, repos.Tokens.Put(ctx, auth.TokenRecord{Subject: string(id), Kind: auth.TokenEmailVerification, Digest: digest, ExpiresAt: now.Add(time.Hour)}))
	require.NoError(t, repos.Sessions.Put(ctx, auth.SessionRecord{Principal: auth.Principal{UserID: id}, Digest: digest, ExpiresAt: now.Add(time.Hour)}))
	_, err := repos.Sessions.Rotate(ctx, digest, [32]byte{2}, now)
	require.NoError(t, err)
	require.NoError(t, repos.Sessions.RevokeAll(ctx, id, now))
	pat, err := security.NewPATService(f.pool, integrationClock{now: now}).Issue(ctx, security.PATIssue{Principal: string(id), Name: "test", Scopes: []security.Scope{security.ScopeVehiclesRead}})
	require.NoError(t, err)
	require.NoError(t, f.pool.RevokePATForOwner(ctx, string(id), pat.Record.ID, now))

	canceled, cancel := context.WithCancel(ctx)
	cancel()
	_, err = repos.Tokens.Take(canceled, digest, now)
	require.ErrorIs(t, err, context.Canceled)
	_, err = repos.Sessions.Get(canceled, digest, now)
	require.ErrorIs(t, err, context.Canceled)
	_, err = repos.Sessions.Rotate(canceled, digest, [32]byte{3}, now)
	require.ErrorIs(t, err, context.Canceled)
	require.ErrorIs(t, f.pool.ReplacePasswordAndRevokeSessions(ctx, account.PasswordReplacement{UserID: auth.UserID(uuid.NewString()), At: now}), auth.ErrUserNotFound)

	attempt := account.VerificationAttempt{At: now, Digest: digest, Audit: account.AuditEvent{ID: uuid.New(), Action: account.ActionVerify}}
	_, err = f.pool.Pool().Exec(ctx, "ALTER TABLE users ADD CONSTRAINT reject_verification CHECK (verified_at IS NULL)")
	require.NoError(t, err)
	_, err = f.pool.ConsumeAndVerify(ctx, attempt)
	var pgErr *pgconn.PgError
	require.ErrorAs(t, err, &pgErr)
	require.Equal(t, "reject_verification", pgErr.ConstraintName)
	_, err = f.pool.Pool().Exec(ctx, "ALTER TABLE users DROP CONSTRAINT reject_verification")
	require.NoError(t, err)
	verified, err := f.pool.ConsumeAndVerify(ctx, attempt)
	require.NoError(t, err)
	require.Equal(t, id, verified)
	_, err = f.pool.ConsumeAndVerify(ctx, attempt)
	require.ErrorIs(t, err, account.ErrTokenInvalid)
	_, err = f.pool.Pool().Exec(ctx, "ALTER TABLE verification_tokens RENAME COLUMN consumed_at TO unavailable")
	require.NoError(t, err)
	_, err = f.pool.ConsumeAndVerify(ctx, attempt)
	require.ErrorAs(t, err, &pgErr)
	require.Equal(t, "42703", pgErr.Code)
}

func TestStoreIntegrityProfileAndTripCSV(t *testing.T) {
	f := newStoreFixture(t)
	ctx := t.Context()
	input := integrationVehicleInput()
	input.Mode = "trip"
	created, err := vehicle.NewService(f.pool, fixedIntegrationClock).Create(ctx, f.owner, input)
	require.NoError(t, err)
	p, err := f.pool.GetVehicleProfile(ctx, f.owner, created.ID)
	require.NoError(t, err)
	active, err := f.pool.GetVehicleEntryContext(ctx, f.owner, created.ID)
	require.NoError(t, err)
	p.Nickname = "Renamed"
	_, err = f.pool.UpdateVehicleProfile(ctx, p, p.RowVersion, &store.CalculationEpoch{ID: active.EpochID, VehicleID: p.ID, UserID: f.owner, Mode: p.Mode, StartedAt: time.Now()})
	require.ErrorIs(t, err, store.ErrConflict)
	after, err := f.pool.GetVehicleEntryContext(ctx, f.owner, p.ID)
	require.NoError(t, err)
	require.Equal(t, active, after)
	_, err = f.pool.UpdateVehicleProfile(ctx, p, p.RowVersion, nil)
	require.NoError(t, err)

	s, err := importer.New(f.pool, importer.Options{TTL: time.Hour, CSV: csvio.DefaultOptions()})
	require.NoError(t, err)
	csv := strings.Replace(importCSV(p.ID.String(), "8"), "odometer,,,12000,km", "distance,120,km,,", 1)
	preview, err := s.Preview(ctx, f.owner, "trip.csv", strings.NewReader(csv))
	require.NoError(t, err)
	_, err = s.Confirm(ctx, f.owner, preview.Batch.ID, preview.Batch.RowVersion)
	require.NoError(t, err)
	var out strings.Builder
	err = exporter.New(f.pool).Stream(ctx, f.owner, p.ID, exporter.DateRange{From: fixedIntegrationClock(), Until: fixedIntegrationClock().Add(time.Hour)}, &out)
	require.NoError(t, err)
	require.Contains(t, out.String(), ",Renamed,")
	require.Contains(t, out.String(), ",distance,120,km,")
}

func TestStoreIntegrityAtomicDeleteAndRollover(t *testing.T) {
	f := newStoreFixture(t)
	ctx := t.Context()
	_, err := f.pool.Pool().Exec(ctx, `
		CREATE TABLE hold (batch_id uuid REFERENCES import_batches(id));
		ALTER TABLE vehicle_calculation_epochs RENAME COLUMN ended_at TO unavailable;`)
	require.NoError(t, err)
	batch, err := f.pool.CreateImportBatch(ctx, store.ImportBatch{ID: uuid.New(), UserID: f.owner, Status: "pending"})
	require.NoError(t, err)
	_, err = f.pool.AddImportRow(ctx, f.owner, store.ImportRow{ID: uuid.New(), BatchID: batch.ID, RowNumber: 1, RawData: []byte("{}"), Status: "pending"})
	require.NoError(t, err)
	_, err = f.pool.Pool().Exec(ctx, "INSERT INTO hold VALUES ($1)", batch.ID)
	require.NoError(t, err)
	var pgErr *pgconn.PgError
	require.ErrorAs(t, f.pool.DeleteImportBatch(ctx, f.owner, batch.ID), &pgErr)
	require.Equal(t, "23503", pgErr.Code)
	var count int
	require.NoError(t, f.pool.Pool().QueryRow(ctx, "SELECT count(*) FROM import_rows WHERE batch_id=$1", batch.ID).Scan(&count))
	require.Equal(t, 1, count)
	_, err = f.pool.CreateEntryRolloverTransactional(ctx, store.EntryInput{VehicleID: f.vehicle, UserID: f.owner}, "trip", time.Now())
	require.ErrorAs(t, err, &pgErr)
	require.Equal(t, "42703", pgErr.Code)
	require.ErrorContains(t, err, "lock active epoch")
}

func TestStoreIntegrityFillModes(t *testing.T) {
	f := newStoreFixture(t)
	ctx := t.Context()
	_, err := f.pool.Pool().Exec(ctx, "INSERT INTO vehicles (id,user_id,name,mode) VALUES ($1,$2,'Van','none')", f.vehicle, f.owner)
	require.NoError(t, err)
	input := store.EntryInput{ID: uuid.New(), UserID: f.owner, VehicleID: f.vehicle, OccurredAt: time.Now(), FillStatus: "partial", VehicleMode: "none", Volume: stringPtr("10"), VolumeUnit: stringPtr("l")}
	_, err = f.pool.CreateEntry(ctx, input)
	require.NoError(t, err)
	epoch, err := f.pool.GetEntryEpoch(ctx, f.owner, input.ID)
	require.NoError(t, err)
	require.Equal(t, uuid.Nil, epoch)
	input.ID = uuid.New()
	input.VehicleMode = "trip"
	_, err = f.pool.CreateEntry(ctx, input)
	require.ErrorContains(t, err, "fuel_entries_vehicle_input_ck")
	input.DistanceInput = stringPtr("10")
	input.DistanceUnit = stringPtr("km")
	input.VehicleMode = "none"
	_, err = f.pool.CreateEntry(ctx, input)
	require.ErrorContains(t, err, "fuel_entries_vehicle_input_ck")
}
