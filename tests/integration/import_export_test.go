package integration

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"gitlab.com/fueltracker/fueltracker/internal/csvio"
	"gitlab.com/fueltracker/fueltracker/internal/domain"
	"gitlab.com/fueltracker/fueltracker/internal/exporter"
	"gitlab.com/fueltracker/fueltracker/internal/importer"
	"gitlab.com/fueltracker/fueltracker/internal/store"
)

type fixedImportClock struct{ now time.Time }

func (c *fixedImportClock) Now() time.Time { return c.now }

func TestImport_preview_confirm_is_atomic_owner_bound_and_expiring(t *testing.T) {
	// Given
	f := newStoreFixture(t)
	now := time.Date(2026, 8, 23, 12, 0, 0, 0, time.UTC)
	clock := &fixedImportClock{now: now}
	service, err := importer.New(f.pool, importer.Options{TTL: time.Hour, Clock: clock, CSV: csvio.DefaultOptions()})
	require.NoError(t, err)
	_, err = f.pool.CreateVehicle(context.Background(), store.Vehicle{ID: f.vehicle, UserID: f.owner, Name: "Truck", Mode: "odometer"})
	require.NoError(t, err)

	// When
	preview, err := service.Preview(context.Background(), f.owner, "../unsafe/fuel.csv", strings.NewReader(importCSV(f.vehicle.String(), "10")))

	// Then
	require.NoError(t, err)
	require.Equal(t, "fuel.csv", preview.Batch.Filename)
	require.Equal(t, 1, preview.RowCount)
	_, err = service.Confirm(context.Background(), f.other, preview.Batch.ID, preview.Batch.RowVersion)
	require.ErrorIs(t, err, store.ErrNotFound)
	_, err = service.Confirm(context.Background(), f.owner, preview.Batch.ID, preview.Batch.RowVersion)
	require.NoError(t, err)
	var entries int
	require.NoError(t, f.pool.Pool().QueryRow(context.Background(), "SELECT count(*) FROM fuel_entries WHERE user_id=$1", f.owner).Scan(&entries))
	require.Equal(t, 1, entries)

	// When
	stale, err := service.Preview(context.Background(), f.owner, "fuel.csv", strings.NewReader(importCSV(f.vehicle.String(), "11")))
	require.NoError(t, err)
	_, err = service.Confirm(context.Background(), f.owner, stale.Batch.ID, stale.Batch.RowVersion+1)

	// Then
	require.ErrorIs(t, err, importer.ErrStale)
	require.NoError(t, service.Cancel(context.Background(), f.owner, stale.Batch.ID))

	// When
	expired, err := service.Preview(context.Background(), f.owner, "fuel.csv", strings.NewReader(importCSV(f.vehicle.String(), "12")))
	require.NoError(t, err)
	clock.now = now.Add(time.Hour)
	_, err = service.Confirm(context.Background(), f.owner, expired.Batch.ID, expired.Batch.RowVersion)

	// Then
	require.ErrorIs(t, err, importer.ErrExpired)
	_, err = f.pool.GetImportBatch(context.Background(), f.owner, expired.Batch.ID)
	require.ErrorIs(t, err, store.ErrNotFound)
	var afterExpiry int
	require.NoError(t, f.pool.Pool().QueryRow(context.Background(), "SELECT count(*) FROM fuel_entries WHERE user_id=$1", f.owner).Scan(&afterExpiry))
	require.Equal(t, entries, afterExpiry)
}

func TestImport_invalid_row_rolls_back_every_entry(t *testing.T) {
	// Given
	f := newStoreFixture(t)
	_, err := f.pool.CreateVehicle(context.Background(), store.Vehicle{ID: f.vehicle, UserID: f.owner, Name: "Truck", Mode: "odometer"})
	require.NoError(t, err)
	service, err := importer.New(f.pool, importer.Options{TTL: time.Hour, CSV: csvio.DefaultOptions()})
	require.NoError(t, err)
	input := importCSV(f.vehicle.String(), "10") + strings.Split(importCSV(f.vehicle.String(), "bad"), "\n")[1] + "\n"

	// When
	preview, err := service.Preview(context.Background(), f.owner, "fuel.csv", strings.NewReader(input))
	require.NoError(t, err)
	_, err = service.Confirm(context.Background(), f.owner, preview.Batch.ID, preview.Batch.RowVersion)

	// Then
	require.ErrorIs(t, err, importer.ErrInvalid)
	var entries int
	require.NoError(t, f.pool.Pool().QueryRow(context.Background(), "SELECT count(*) FROM fuel_entries WHERE user_id=$1", f.owner).Scan(&entries))
	require.Zero(t, entries)
}

func TestImport_confirm_same_batch_version_allows_exactly_one_commit(t *testing.T) {
	// Given
	f := newStoreFixture(t)
	_, err := f.pool.CreateVehicle(context.Background(), store.Vehicle{ID: f.vehicle, UserID: f.owner, Name: "Truck", Mode: "odometer"})
	require.NoError(t, err)
	service, err := importer.New(f.pool, importer.Options{TTL: time.Hour, CSV: csvio.DefaultOptions()})
	require.NoError(t, err)
	preview, err := service.Preview(context.Background(), f.owner, "fuel.csv", strings.NewReader(importCSV(f.vehicle.String(), "10")))
	require.NoError(t, err)

	// When
	results := make(chan error, 2)
	var group sync.WaitGroup
	group.Add(2)
	for range 2 {
		go func() {
			defer group.Done()
			_, confirmErr := service.Confirm(context.Background(), f.owner, preview.Batch.ID, preview.Batch.RowVersion)
			results <- confirmErr
		}()
	}
	group.Wait()
	close(results)

	// Then
	var successes, conflicts int
	for confirmErr := range results {
		if confirmErr == nil {
			successes++
			continue
		}
		require.True(t, errors.Is(confirmErr, store.ErrNotFound) || errors.Is(confirmErr, importer.ErrStale))
		conflicts++
	}
	require.Equal(t, 1, successes)
	require.Equal(t, 1, conflicts)
	var entries int
	require.NoError(t, f.pool.Pool().QueryRow(context.Background(), "SELECT count(*) FROM fuel_entries WHERE user_id=$1", f.owner).Scan(&entries))
	require.Equal(t, 1, entries)
}

func TestImport_preview_confirm_handles_bounded_1000_row_fixture(t *testing.T) {
	// Given
	f := newStoreFixture(t)
	_, err := f.pool.CreateVehicle(context.Background(), store.Vehicle{ID: f.vehicle, UserID: f.owner, Name: "Truck", Mode: "odometer"})
	require.NoError(t, err)
	service, err := importer.New(f.pool, importer.Options{TTL: time.Hour, CSV: csvio.DefaultOptions()})
	require.NoError(t, err)
	header, firstRow, found := strings.Cut(importCSV(f.vehicle.String(), "10"), "\n")
	require.True(t, found)
	var input strings.Builder
	_, err = input.WriteString(header)
	require.NoError(t, err)
	err = input.WriteByte('\n')
	require.NoError(t, err)
	for range 1001 {
		_, err = input.WriteString(firstRow)
		require.NoError(t, err)
		err = input.WriteByte('\n')
		require.NoError(t, err)
	}

	// When
	preview, err := service.Preview(context.Background(), f.owner, "1000.csv", strings.NewReader(input.String()))
	require.NoError(t, err)
	streamedRows := 0
	streamErr := service.StreamRows(context.Background(), f.owner, preview.Batch.ID, func(importer.Row) error {
		streamedRows++
		return nil
	})
	require.NoError(t, streamErr)
	require.Equal(t, 1001, streamedRows)
	result, err := service.Confirm(context.Background(), f.owner, preview.Batch.ID, preview.Batch.RowVersion)

	// Then
	require.NoError(t, err)
	require.Equal(t, 1001, preview.Report.Rows)
	require.Equal(t, 1001, result.Rows)
	var entries int
	require.NoError(t, f.pool.Pool().QueryRow(context.Background(), "SELECT count(*) FROM fuel_entries WHERE user_id=$1", f.owner).Scan(&entries))
	require.Equal(t, 1001, entries)
}

func TestExport_streams_reparseable_original_units_and_safe_filename(t *testing.T) {
	// Given
	f := newStoreFixture(t)
	now := time.Date(2026, 8, 23, 12, 0, 0, 0, time.UTC)
	_, err := f.pool.CreateVehicle(context.Background(), store.Vehicle{ID: f.vehicle, UserID: f.owner, Name: "=Truck", Mode: "odometer"})
	require.NoError(t, err)
	_, err = f.pool.CreateEntry(context.Background(), store.EntryInput{ID: uuid.New(), UserID: f.owner, VehicleID: f.vehicle, OccurredAt: now, FillStatus: "full", VehicleMode: "odometer", DistanceInput: stringPtr("12000"), DistanceUnit: stringPtr("km"), Volume: stringPtr("40"), VolumeUnit: stringPtr("l"), UnitPrice: stringPtr("1.5"), Currency: stringPtr("USD")})
	require.NoError(t, err)
	service := exporter.New(f.pool)
	var output strings.Builder

	// When
	err = service.Stream(context.Background(), f.owner, f.vehicle, exporter.DateRange{From: now.Add(-time.Minute), Until: now.Add(time.Minute)}, &output)

	// Then
	require.NoError(t, err)
	require.Contains(t, exporter.Filename(f.vehicle, "2026/08/23", "2026/08/24"), "fuel-")
	var records int
	_, err = csvio.Parse(context.Background(), strings.NewReader(output.String()), csvio.DefaultOptions(), func(record csvio.Record) error {
		records++
		require.Equal(t, "=Truck", record.VehicleName.String())
		require.Equal(t, "km", distanceUnit(record))
		return nil
	})
	require.NoError(t, err)
	require.Equal(t, 1, records)
	require.NotContains(t, output.String(), ",=Truck,")
}

func importCSV(vehicle, volume string) string {
	return "schema_version,vehicle_id,vehicle_name,occurrence_time,local_date,offset_minutes,tracking_mode,distance,distance_unit,odometer,odometer_unit,volume,volume_unit,total_price,unit_price,currency,fill_status,fuel_type,station,city_percentage,tags,notes\n" + "1," + vehicle + ",Truck,2026-08-23T12:00:00Z,2026-08-23,0,odometer,,,12000,km," + volume + ",l,,1.5,USD,full,petrol,Station,,,\n"
}

func distanceUnit(record csvio.Record) string {
	if record.Odometer == nil {
		return ""
	}
	if record.Odometer.Unit() == domain.Kilometers {
		return "km"
	}
	return "mi"
}
