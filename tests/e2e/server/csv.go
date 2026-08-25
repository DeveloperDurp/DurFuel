// Package main contains the deterministic browser fixture server.
package main

import (
	"context"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"gitlab.com/fueltracker/fueltracker/internal/csvio"
	"gitlab.com/fueltracker/fueltracker/internal/exporter"
	"gitlab.com/fueltracker/fueltracker/internal/importer"
	"gitlab.com/fueltracker/fueltracker/internal/store"
)

type fakeCSV struct {
	vehicle *fakeVehicles
	batches map[uuid.UUID]fakeBatch
	mu      sync.Mutex
}

type fakeBatch struct {
	owner     uuid.UUID
	version   int64
	rows      int
	rejected  bool
	expired   bool
	confirmed bool
}

func newFakeCSV(vehicle *fakeVehicles) *fakeCSV {
	return &fakeCSV{vehicle: vehicle, batches: make(map[uuid.UUID]fakeBatch)}
}

func (fake *fakeCSV) reset() {
	fake.mu.Lock()
	fake.batches = make(map[uuid.UUID]fakeBatch)
	fake.mu.Unlock()
}

func (fake *fakeCSV) GetVehicle(_ context.Context, owner, id uuid.UUID) (store.Vehicle, error) {
	if id != fake.vehicle.vehicleID() || owner != testUser {
		return store.Vehicle{}, store.ErrNotFound
	}
	return store.Vehicle{ID: id, UserID: owner, Name: "E2E vehicle"}, nil
}

func (fake *fakeCSV) Preview(
	_ context.Context, owner uuid.UUID, filename string, source io.Reader,
) (importer.Preview, error) {
	body, err := io.ReadAll(source)
	if err != nil {
		return importer.Preview{}, err
	}
	text := string(body)
	id := uuid.New()
	expires := time.Now().Add(time.Hour)
	batch := fakeBatch{owner: owner, version: 1, rows: 2, rejected: strings.Contains(text, "invalid")}
	if strings.Contains(text, "expired") {
		expires = time.Now().Add(-time.Minute)
		batch.expired = true
	}
	fake.mu.Lock()
	fake.batches[id] = batch
	fake.mu.Unlock()
	preview := importer.Preview{
		Batch: store.ImportBatch{
			ID: id, UserID: owner, Filename: filename, ExpiresAt: &expires, RowVersion: batch.version,
		},
		RowCount: batch.rows,
	}
	if batch.rejected {
		preview.Rejected = 1
	}
	if strings.Contains(text, "duplicate") {
		preview.Report.Advisories = []csvio.Advisory{{Row: 2, Fingerprint: "e2e", Message: "duplicate advisory"}}
	}
	return preview, nil
}

func (fake *fakeCSV) Confirm(
	_ context.Context, owner, batchID uuid.UUID, version int64,
) (importer.CommitResult, error) {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	batch, ok := fake.batches[batchID]
	if !ok || batch.owner != owner {
		return importer.CommitResult{}, store.ErrNotFound
	}
	if batch.confirmed || batch.version != version {
		return importer.CommitResult{}, importer.ErrStale
	}
	if batch.expired {
		return importer.CommitResult{}, importer.ErrExpired
	}
	if batch.rejected {
		return importer.CommitResult{}, importer.ErrInvalid
	}
	batch.confirmed = true
	fake.batches[batchID] = batch
	return importer.CommitResult{BatchID: batchID, Rows: batch.rows}, nil
}

func (fake *fakeCSV) Cancel(_ context.Context, owner, batchID uuid.UUID) error {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	batch, ok := fake.batches[batchID]
	if !ok || batch.owner != owner {
		return store.ErrNotFound
	}
	delete(fake.batches, batchID)
	return nil
}

func (fake *fakeCSV) StreamRows(_ context.Context, owner, batchID uuid.UUID, sink importer.RowSink) error {
	fake.mu.Lock()
	batch, ok := fake.batches[batchID]
	fake.mu.Unlock()
	if !ok || batch.owner != owner {
		return store.ErrNotFound
	}
	if !batch.rejected {
		return nil
	}
	return sink(importer.Row{Number: 3, Status: "rejected", Error: "row 3: invalid fixture"})
}

func (fake *fakeCSV) Stream(
	ctx context.Context, owner, vehicleID uuid.UUID, _ exporter.DateRange, destination io.Writer,
) error {
	if _, err := fake.GetVehicle(ctx, owner, vehicleID); err != nil {
		return err
	}
	row := "1," + vehicleID.String() + ",E2E vehicle,2026-08-23T12:00:00Z,2026-08-23," +
		"0,odometer,,,10000,km,40,l,,1.50,USD,full,,,,,exported note\n"
	header := "schema_version,vehicle_id,vehicle_name,occurrence_time,local_date,offset_minutes," +
		"tracking_mode,distance,distance_unit,odometer,odometer_unit,volume,volume_unit," +
		"total_price,unit_price,currency,fill_status,fuel_type,station,city_percentage,tags,notes\n"
	_, err := io.WriteString(destination, header+row)
	return err
}
