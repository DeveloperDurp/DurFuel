package integration

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	"gitlab.com/fueltracker/fueltracker/internal/csvio"
	"gitlab.com/fueltracker/fueltracker/internal/exporter"
	"gitlab.com/fueltracker/fueltracker/internal/importer"
	"gitlab.com/fueltracker/fueltracker/internal/store"
	"gitlab.com/fueltracker/fueltracker/internal/vehicle"
)

func TestImportExport_completed_batch_is_final(t *testing.T) {
	ctx := t.Context()
	f := newStoreFixture(t)
	car, err := vehicle.NewService(f.pool, fixedIntegrationClock).Create(ctx, f.owner, integrationVehicleInput())
	require.NoError(t, err)
	clock := &fixedImportClock{now: fixedIntegrationClock()}
	service, err := importer.New(f.pool, importer.Options{TTL: time.Hour, Clock: clock})
	require.NoError(t, err)
	preview, err := service.Preview(ctx, f.owner, "fuel.csv", strings.NewReader(importCSV(car.ID.String(), "10")))
	require.NoError(t, err)
	id := preview.Batch.ID
	_, err = service.Confirm(ctx, f.owner, id, preview.Batch.RowVersion)
	require.NoError(t, err)
	batch, err := f.pool.GetImportBatch(ctx, f.owner, id)
	require.NoError(t, err)
	require.Equal(t, "completed", batch.Status)
	_, err = service.Confirm(ctx, f.owner, id, batch.RowVersion)
	require.ErrorIs(t, err, importer.ErrStale)
	require.ErrorIs(t, f.pool.UpdateImportBatch(ctx, f.owner, id, "processing", nil, batch.RowVersion), store.ErrNotFound)
	clock.now = clock.now.Add(time.Hour)
	_, err = service.Confirm(ctx, f.owner, id, batch.RowVersion)
	require.ErrorIs(t, err, importer.ErrStale)
	require.ErrorIs(t, service.Cancel(ctx, f.owner, id), store.ErrNotFound)
	after, err := f.pool.GetImportBatch(ctx, f.owner, id)
	require.NoError(t, err)
	require.Equal(t, batch, after)
	require.NoError(t, service.StreamRows(ctx, f.owner, id, func(importer.Row) error { t.Fatal("completed batch retained a row"); return nil }))
	entries, err := f.pool.ListEntries(ctx, f.owner, car.ID, nil, 10)
	require.NoError(t, err)
	require.Len(t, entries, 1)
}

func TestImportExport_unpriced_rows_and_apostrophes(t *testing.T) {
	ctx := t.Context()
	f := newStoreFixture(t)
	profile := integrationVehicleInput()
	profile.Nickname = "'98 Civic"
	car, err := vehicle.NewService(f.pool, fixedIntegrationClock).Create(ctx, f.owner, profile)
	require.NoError(t, err)
	service, err := importer.New(f.pool, importer.Options{TTL: time.Hour})
	require.NoError(t, err)
	input := strings.Replace(importCSV(car.ID.String(), "10"), "10,l,,1.5,USD,full,petrol,Station,,,", "10,l,,,USD,full,petrol,Station,,,''=literal", 1)
	_, row, _ := strings.Cut(input, "\n")
	input += strings.Replace(row, "10,l,,,USD,full", ",,,,USD,missed", 1) + strings.Replace(row, "10,l,,,USD,full", "10,l,5,,USD,partial", 1)
	preview, err := service.Preview(ctx, f.owner, "fuel.csv", strings.NewReader(input))
	require.NoError(t, err)
	require.Zero(t, preview.Rejected)
	result, err := service.Confirm(ctx, f.owner, preview.Batch.ID, preview.Batch.RowVersion)
	require.NoError(t, err)
	require.Equal(t, 3, result.Rows)
	entries, err := f.pool.ListEntries(ctx, f.owner, car.ID, nil, 10)
	require.NoError(t, err)
	require.Len(t, entries, 3)
	for _, entry := range entries {
		require.Nil(t, entry.UnitPrice)
		require.Nil(t, entry.Currency)
		require.Equal(t, stringPtr("'=literal"), entry.Notes)
	}
	var output strings.Builder
	now := fixedIntegrationClock()
	require.NoError(t, exporter.New(f.pool).Stream(ctx, f.owner, car.ID, exporter.DateRange{From: now, Until: now.Add(time.Hour)}, &output))
	require.Contains(t, output.String(), ",''98 Civic,")
	require.Contains(t, output.String(), ",''=literal")
	report, err := csvio.Parse(ctx, strings.NewReader(output.String()), csvio.DefaultOptions(), func(r csvio.Record) error {
		require.Equal(t, profile.Nickname, r.VehicleName)
		require.Equal(t, "'=literal", r.Notes)
		require.Nil(t, r.UnitPrice)
		require.Equal(t, "USD", r.Currency.String())
		return nil
	})
	require.NoError(t, err)
	require.Equal(t, 3, report.Rows)
}

func TestImportExport_distance_stages_trip_and_rolls_back_after_mode_change(t *testing.T) {
	ctx := t.Context()
	f := newStoreFixture(t)
	profile := integrationVehicleInput()
	vehicles := vehicle.NewService(f.pool, fixedIntegrationClock)
	first, err := vehicles.Create(ctx, f.owner, profile)
	require.NoError(t, err)
	profile.Nickname = "Trip car"
	profile.Mode = "trip"
	car, err := vehicles.Create(ctx, f.owner, profile)
	require.NoError(t, err)
	service, err := importer.New(f.pool, importer.Options{TTL: time.Hour})
	require.NoError(t, err)
	_, row, _ := strings.Cut(importCSV(car.ID.String(), "10"), "\n")
	input := importCSV(first.ID.String(), "10") + strings.Replace(row, "odometer,,,12000,km", "distance,12,mi,,", 1)
	preview, err := service.Preview(ctx, f.owner, "trip.csv", strings.NewReader(input))
	require.NoError(t, err)
	require.Equal(t, 2, preview.Report.Rows)
	var mode, distance, unit string
	require.NoError(t, f.pool.Pool().QueryRow(ctx, `SELECT raw_data->>'VehicleMode',raw_data->>'DistanceInput',raw_data->>'DistanceUnit'
 FROM import_rows WHERE batch_id=$1 AND row_number=3`, preview.Batch.ID).Scan(&mode, &distance, &unit))
	require.Equal(t, "trip", mode)
	require.Equal(t, "12", distance)
	require.Equal(t, "mi", unit)

	_, err = vehicles.ChangeMode(ctx, f.owner, car.ID, "odometer", true, car.Version)
	require.NoError(t, err)
	_, err = service.Confirm(ctx, f.owner, preview.Batch.ID, preview.Batch.RowVersion)
	require.ErrorIs(t, err, importer.ErrInvalid)
	batch, err := f.pool.GetImportBatch(ctx, f.owner, preview.Batch.ID)
	require.NoError(t, err)
	require.Equal(t, preview.Batch, batch)
	var staged int
	require.NoError(t, service.StreamRows(ctx, f.owner, batch.ID, func(importer.Row) error { staged++; return nil }))
	require.Equal(t, 2, staged)
	var count int
	require.NoError(t, f.pool.Pool().QueryRow(ctx, "SELECT count(*) FROM fuel_entries WHERE user_id=$1", f.owner).Scan(&count))
	require.Zero(t, count)
}

func pauseImportWrite(t *testing.T, ctx context.Context, f *storeFixture, lockSQL string) pgx.Tx {
	t.Helper()
	gate, err := f.pool.Pool().Begin(ctx)
	require.NoError(t, err)
	t.Cleanup(func() {
		if rollbackErr := gate.Rollback(context.WithoutCancel(ctx)); rollbackErr != nil {
			require.ErrorIs(t, rollbackErr, pgx.ErrTxClosed)
		}
	})
	_, err = gate.Exec(ctx, lockSQL)
	require.NoError(t, err)
	return gate
}

// Each fixture owns a database. Wait for real lock contention before releasing the competing writes.
func waitForBlockedWrites(t *testing.T, ctx context.Context, f *storeFixture, want int) {
	t.Helper()
	require.Eventually(t, func() bool {
		var blocked int
		err := f.pool.Pool().QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity
 WHERE datname=current_database() AND cardinality(pg_blocking_pids(pid)) > 0`).Scan(&blocked)
		return err == nil && blocked == want
	}, 5*time.Second, 10*time.Millisecond)
}

func TestImportExport_cancel_during_confirmation(t *testing.T) {
	f := newStoreFixture(t)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	car, err := vehicle.NewService(f.pool, fixedIntegrationClock).Create(ctx, f.owner, integrationVehicleInput())
	require.NoError(t, err)
	service, err := importer.New(f.pool, importer.Options{TTL: time.Hour})
	require.NoError(t, err)
	preview, err := service.Preview(ctx, f.owner, "fuel.csv", strings.NewReader(importCSV(car.ID.String(), "10")))
	require.NoError(t, err)
	id := preview.Batch.ID

	// Permit SELECT FOR UPDATE but pause Cancel between its row and batch deletes.
	gate := pauseImportWrite(t, ctx, f, "LOCK TABLE import_batches IN SHARE MODE")
	canceled := make(chan error, 1)
	go func() { canceled <- service.Cancel(ctx, f.owner, id) }()
	waitForBlockedWrites(t, ctx, f, 1)
	var staged int
	require.NoError(t, gate.QueryRow(ctx, "SELECT count(*) FROM import_rows WHERE batch_id=$1", id).Scan(&staged))

	confirmed := make(chan error, 1)
	go func() {
		_, confirmErr := service.Confirm(ctx, f.owner, id, preview.Batch.RowVersion)
		confirmed <- confirmErr
	}()
	waitForBlockedWrites(t, ctx, f, 2)
	require.NoError(t, gate.Commit(ctx))
	require.NoError(t, <-canceled)
	require.ErrorIs(t, <-confirmed, store.ErrNotFound)
	require.Equal(t, 1, staged, "the pending preview must remain intact until cancellation commits")
	_, err = f.pool.GetImportBatch(ctx, f.owner, id)
	require.ErrorIs(t, err, store.ErrNotFound)
	entries, err := f.pool.ListEntries(ctx, f.owner, car.ID, nil, 10)
	require.NoError(t, err)
	require.Empty(t, entries)
}

func TestImportExport_mode_change_during_confirmation(t *testing.T) {
	f := newStoreFixture(t)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	vehicles := vehicle.NewService(f.pool, fixedIntegrationClock)
	car, err := vehicles.Create(ctx, f.owner, integrationVehicleInput())
	require.NoError(t, err)
	service, err := importer.New(f.pool, importer.Options{TTL: time.Hour})
	require.NoError(t, err)
	preview, err := service.Preview(ctx, f.owner, "fuel.csv", strings.NewReader(importCSV(car.ID.String(), "10")))
	require.NoError(t, err)
	before, err := f.pool.GetVehicleEntryContext(ctx, f.owner, car.ID)
	require.NoError(t, err)

	// Pause the insert after Confirm has selected the vehicle and its epoch.
	gate := pauseImportWrite(t, ctx, f, "LOCK TABLE fuel_entries IN SHARE MODE")
	confirmed := make(chan error, 1)
	go func() {
		_, confirmErr := service.Confirm(ctx, f.owner, preview.Batch.ID, preview.Batch.RowVersion)
		confirmed <- confirmErr
	}()
	waitForBlockedWrites(t, ctx, f, 1)
	changed := make(chan error, 1)
	go func() {
		_, changeErr := vehicles.ChangeMode(ctx, f.owner, car.ID, "trip", true, car.Version)
		changed <- changeErr
	}()
	waitForBlockedWrites(t, ctx, f, 2)
	require.NoError(t, gate.Commit(ctx))
	require.NoError(t, <-confirmed)
	require.NoError(t, <-changed)
	entries, err := f.pool.ListEntries(ctx, f.owner, car.ID, nil, 10)
	require.NoError(t, err)
	require.Len(t, entries, 1)
	epoch, err := f.pool.GetEntryEpoch(ctx, f.owner, entries[0].ID)
	require.NoError(t, err)
	require.Equal(t, before.EpochID, epoch)
	after, err := f.pool.GetVehicleEntryContext(ctx, f.owner, car.ID)
	require.NoError(t, err)
	require.Equal(t, "trip", after.Mode)
	require.NotEqual(t, epoch, after.EpochID)
}
