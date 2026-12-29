// Package main contains the deterministic browser fixture server.
package main

import (
	"context"
	"errors"
	"io"
	"math"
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
	expires   time.Time
	owner     uuid.UUID
	version   int64
	records   []csvio.Record
	rejected  *csvio.RowError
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

func (fake *fakeCSV) expire() {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	for id, batch := range fake.batches {
		batch.expires = time.Time{}
		fake.batches[id] = batch
	}
}

func (fake *fakeCSV) GetVehicle(ctx context.Context, owner, id uuid.UUID) (store.Vehicle, error) {
	item, err := fake.vehicle.GetVehicleProfile(ctx, owner, id)
	if err != nil {
		return store.Vehicle{}, store.ErrNotFound
	}
	return store.Vehicle{ID: id, UserID: owner, Name: item.Nickname}, nil
}

func (fake *fakeCSV) Preview(
	ctx context.Context, owner uuid.UUID, filename string, source io.Reader,
) (importer.Preview, error) {
	batch := fakeBatch{owner: owner, version: 1, expires: time.Now().Add(time.Hour)}
	report, err := csvio.Parse(ctx, source, csvio.DefaultOptions(), func(record csvio.Record) error {
		id, parseErr := uuid.Parse(record.VehicleID.String())
		if parseErr != nil {
			return parseErr
		}
		if _, getErr := fake.GetVehicle(ctx, owner, id); getErr != nil {
			return getErr
		}
		batch.records = append(batch.records, record)
		return nil
	})
	if err != nil && !errors.As(err, &batch.rejected) {
		return importer.Preview{}, err
	}
	id := uuid.New()
	fake.mu.Lock()
	fake.batches[id] = batch
	fake.mu.Unlock()
	preview := importer.Preview{
		Batch: store.ImportBatch{
			ID: id, UserID: owner, Filename: filename, ExpiresAt: &batch.expires, RowVersion: batch.version,
		},
		RowCount: report.Rows, Report: report,
	}
	if batch.rejected != nil {
		preview.RowCount++
		preview.Rejected = 1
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
	if !time.Now().Before(batch.expires) {
		return importer.CommitResult{}, importer.ErrExpired
	}
	if batch.rejected != nil {
		return importer.CommitResult{}, importer.ErrInvalid
	}
	batch.confirmed = true
	fake.batches[batchID] = batch
	return importer.CommitResult{BatchID: batchID, Rows: len(batch.records)}, nil
}

func (fake *fakeCSV) Cancel(_ context.Context, owner, batchID uuid.UUID) error {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	batch, ok := fake.batches[batchID]
	if !ok || batch.owner != owner {
		return store.ErrNotFound
	}
	if batch.confirmed {
		return importer.ErrStale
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
	if batch.rejected == nil {
		return nil
	}
	number := batch.rejected.Row
	if number < 1 || number > math.MaxInt32 {
		return errors.New("CSV row number out of range")
	}
	return sink(importer.Row{Number: int32(number), Status: "rejected", Error: batch.rejected.Error()})
}

func (fake *fakeCSV) Stream(
	ctx context.Context, owner, vehicleID uuid.UUID, dates exporter.DateRange, destination io.Writer,
) error {
	if _, err := fake.GetVehicle(ctx, owner, vehicleID); err != nil {
		return err
	}
	var records []csvio.Record
	fake.mu.Lock()
	for _, batch := range fake.batches {
		if !batch.confirmed || batch.owner != owner {
			continue
		}
		for _, record := range batch.records {
			when := record.Occurrence.Time()
			if record.VehicleID.String() == vehicleID.String() && !when.Before(dates.From) && when.Before(dates.Until) {
				records = append(records, record)
			}
		}
	}
	fake.mu.Unlock()
	return csvio.Export(ctx, destination, records)
}
