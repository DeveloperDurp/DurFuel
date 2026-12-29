package integration

import (
	"bytes"
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"gitlab.com/fueltracker/fueltracker/internal/csvio"
	"gitlab.com/fueltracker/fueltracker/internal/exporter"
	"gitlab.com/fueltracker/fueltracker/internal/fuelentry"
	"gitlab.com/fueltracker/fueltracker/internal/store"
	"gitlab.com/fueltracker/fueltracker/internal/vehicle"
)

func TestFuelEntryService_postgres_full_partial_full_history_and_crud(t *testing.T) {
	fixture := newStoreFixture(t)
	service := fuelentry.NewService(fixture.pool, fixedIntegrationClock)
	vehicleService := vehicle.NewService(fixture.pool, fixedIntegrationClock)
	createdVehicle, err := vehicleService.Create(context.Background(), fixture.owner, integrationVehicleInput())
	require.NoError(t, err)

	// Given a full, partial, and ending full sequence.
	first, err := service.Create(context.Background(), fixture.owner, createdVehicle.ID, fuelInput("2026-08-20T12:00:00Z", "100", "10", "full"))
	require.NoError(t, err)
	partial, err := service.Create(context.Background(), fixture.owner, createdVehicle.ID, fuelInput("2026-08-21T12:00:00Z", "105", "5", "partial"))
	require.NoError(t, err)
	last, err := service.Create(context.Background(), fixture.owner, createdVehicle.ID, fuelInput("2026-08-22T12:00:00Z", "110", "5", "full"))
	require.NoError(t, err)

	require.Equal(t, "30", last.Impact.Result.Totals.Spend["USD"].String())
	// When the history is listed in cursor pages.
	page, err := service.ListByTag(context.Background(), fixture.owner, createdVehicle.ID, "", nil, 2)

	// Then entries are owner-scoped and ordered by occurrence, not insertion order.
	require.NoError(t, err)
	require.Len(t, page.Entries, 2)
	require.Equal(t, last.ID, page.Entries[0].ID)
	require.NotNil(t, page.NextCursor)
	require.Equal(t, partial.ID, page.Entries[1].ID)

	// When the partial entry is edited under its current row version.
	editedInput := fuelInput("2026-08-21T12:00:00Z", "106", "6", "partial")
	edited, err := service.Update(context.Background(), fixture.owner, createdVehicle.ID, partial.ID, editedInput, partial.RowVersion)

	// Then the edit is returned with a new version and the anchor remains stable.
	require.NoError(t, err)
	require.Equal(t, "6.000000", valueOrEmpty(edited.Volume))
	require.Greater(t, edited.RowVersion, partial.RowVersion)

	// When the first anchor is deleted with its current version.
	impact, err := service.Delete(context.Background(), fixture.owner, createdVehicle.ID, first.ID, first.RowVersion)

	// Then deletion returns the recalculation time and does not disclose another owner.
	require.NoError(t, err)
	require.Equal(t, fixedIntegrationClock(), impact.Until)
	_, err = service.Get(context.Background(), fixture.other, last.ID)
	require.ErrorIs(t, err, store.ErrNotFound)
}

func TestFuelEntryService_postgres_stale_version_and_duplicate_retry_are_safe(t *testing.T) {
	fixture := newStoreFixture(t)
	service := fuelentry.NewService(fixture.pool, fixedIntegrationClock)
	vehicleService := vehicle.NewService(fixture.pool, fixedIntegrationClock)
	createdVehicle, err := vehicleService.Create(context.Background(), fixture.owner, integrationVehicleInput())
	require.NoError(t, err)
	input := fuelInput("2026-08-20T12:00:00Z", "100", "10", "full")

	// Given one persisted entry and a retry with the same occurrence time.
	created, err := service.Create(context.Background(), fixture.owner, createdVehicle.ID, input)
	require.NoError(t, err)
	_, err = service.Create(context.Background(), fixture.owner, createdVehicle.ID, input)
	require.ErrorIs(t, err, fuelentry.ErrDuplicateConfirmationRequired)

	// When a stale writer attempts to edit the entry.
	input.Notes = "stale"
	_, err = service.Update(context.Background(), fixture.owner, createdVehicle.ID, created.ID, input, created.RowVersion-1)

	// Then the precondition fails without changing the stored row.
	require.ErrorIs(t, err, store.ErrNotFound)
	read, err := service.Get(context.Background(), fixture.owner, created.ID)
	require.NoError(t, err)
	require.Nil(t, read.Notes)
}

func TestFuelEntryService_postgres_rollover_starts_epoch_and_rejects_stale_epoch_mutations(t *testing.T) {
	fixture := newStoreFixture(t)
	service := fuelentry.NewService(fixture.pool, fixedIntegrationClock)
	vehicleService := vehicle.NewService(fixture.pool, fixedIntegrationClock)
	createdVehicle, err := vehicleService.Create(context.Background(), fixture.owner, integrationVehicleInput())
	require.NoError(t, err)

	// Given an odometer history whose next reading requires an explicit replacement.
	anchor, err := service.Create(context.Background(), fixture.owner, createdVehicle.ID, fuelInput("2026-08-20T12:00:00Z", "100", "10", "full"))
	require.NoError(t, err)
	rollover := fuelInput("2026-08-21T12:00:00Z", "10", "10", "full")
	rollover.Rollover = true
	replacement, err := service.Create(context.Background(), fixture.owner, createdVehicle.ID, rollover)

	// Then the replacement is a new epoch and the old entry cannot be mutated under it.
	require.NoError(t, err)
	var epochCount int
	err = fixture.pool.Pool().QueryRow(context.Background(), "SELECT count(*) FROM vehicle_calculation_epochs WHERE vehicle_id=$1", createdVehicle.ID).Scan(&epochCount)
	require.NoError(t, err)
	require.Equal(t, 2, epochCount)
	_, err = service.Update(context.Background(), fixture.owner, createdVehicle.ID, anchor.ID, fuelInput("2026-08-20T12:00:00Z", "101", "10", "full"), anchor.RowVersion)
	require.ErrorIs(t, err, fuelentry.ErrEpochMismatch)
	_, err = service.Delete(context.Background(), fixture.owner, createdVehicle.ID, anchor.ID, anchor.RowVersion)
	require.ErrorIs(t, err, fuelentry.ErrEpochMismatch)
	require.NotEqual(t, anchor.ID, replacement.ID)
}

func TestFuelEntryService_postgres_mutation_returns_recalculation_impact(t *testing.T) {
	fixture := newStoreFixture(t)
	service := fuelentry.NewService(fixture.pool, fixedIntegrationClock)
	vehicleService := vehicle.NewService(fixture.pool, fixedIntegrationClock)
	createdVehicle, err := vehicleService.Create(context.Background(), fixture.owner, integrationVehicleInput())
	require.NoError(t, err)
	first, err := service.Create(context.Background(), fixture.owner, createdVehicle.ID, fuelInput("2026-08-20T12:00:00Z", "100", "10", "full"))
	require.NoError(t, err)
	second, err := service.Create(context.Background(), fixture.owner, createdVehicle.ID, fuelInput("2026-08-21T12:00:00Z", "110", "10", "full"))
	require.NoError(t, err)

	// When the ending full entry is edited.
	edited, err := service.Update(context.Background(), fixture.owner, createdVehicle.ID, second.ID, fuelInput("2026-08-21T12:00:00Z", "120", "10", "full"), second.RowVersion)

	// Then callers receive affected interval IDs and aggregate results.
	require.NoError(t, err)
	require.Equal(t, []uuid.UUID{first.ID, second.ID}, edited.Impact.AffectedIntervalIDs)
	result := edited.Impact.Result
	require.NotNil(t, result)
	require.Len(t, result.Intervals, 2)
	require.Equal(t, first.ID.String(), result.Intervals[0].EndingID.String())
	require.Equal(t, second.ID.String(), result.Intervals[1].EndingID.String())
	// 20 miles and 10 US gallons, expressed in canonical kilometres and litres.
	require.Equal(t, "32.18688", result.Intervals[1].Distance.String())
	require.Equal(t, "0.850287", result.Intervals[1].Economy.String())
	require.Equal(t, "32.18688", result.Totals.Distance.String())
	require.Equal(t, "37.854118", result.Totals.Volume.String())
	require.Equal(t, "0.850287", result.Totals.Economy.String())
}

func TestFuelEntryService_postgres_transaction_rollback_removes_entry_and_audit(t *testing.T) {
	fixture := newStoreFixture(t)
	vehicleService := vehicle.NewService(fixture.pool, fixedIntegrationClock)
	createdVehicle, err := vehicleService.Create(context.Background(), fixture.owner, integrationVehicleInput())
	require.NoError(t, err)
	entryID := uuid.New()

	// Given a transaction that writes an entry and then returns an application error.
	err = fixture.pool.InTransaction(context.Background(), func(ctx context.Context, tx *store.Store) error {
		_, createErr := tx.CreateEntry(ctx, store.EntryInput{ID: entryID, UserID: fixture.owner, VehicleID: createdVehicle.ID, OccurredAt: time.Date(2026, 8, 20, 12, 0, 0, 0, time.UTC), FillStatus: "full", VehicleMode: "odometer", DistanceInput: new("100"), DistanceUnit: new("mi"), Volume: new("10"), VolumeUnit: new("gal_us"), UnitPrice: new("3"), Currency: new("USD")})
		if createErr != nil {
			return createErr
		}
		_, auditErr := tx.CreateAudit(ctx, store.AuditEvent{ID: uuid.New(), UserID: &fixture.owner, EntityID: &entryID, Action: "create", EntityType: "fuel_entry", OccurredAt: time.Now().UTC(), Metadata: []byte(`{"test":true}`)})
		if auditErr != nil {
			return auditErr
		}
		return errors.New("force rollback")
	})

	// Then neither the entry nor an audit row survives the rollback.
	require.Error(t, err)
	var entryCount, auditCount int
	require.NoError(t, fixture.pool.Pool().QueryRow(context.Background(), "SELECT count(*) FROM fuel_entries WHERE id=$1", entryID).Scan(&entryCount))
	require.NoError(t, fixture.pool.Pool().QueryRow(context.Background(), "SELECT count(*) FROM audit_events WHERE entity_id=$1", entryID).Scan(&auditCount))
	require.Zero(t, entryCount)
	require.Zero(t, auditCount)
}

func TestFuelEntryService_postgres_concurrent_mutations_have_one_winner_and_no_duplicates(t *testing.T) {
	fixture := newStoreFixture(t)
	service := fuelentry.NewService(fixture.pool, fixedIntegrationClock)
	vehicleService := vehicle.NewService(fixture.pool, fixedIntegrationClock)
	createdVehicle, err := vehicleService.Create(context.Background(), fixture.owner, integrationVehicleInput())
	require.NoError(t, err)
	created, err := service.Create(context.Background(), fixture.owner, createdVehicle.ID, fuelInput("2026-08-20T12:00:00Z", "100", "10", "full"))
	require.NoError(t, err)

	// Given two writers holding the same If-Match version.
	var group sync.WaitGroup
	errorsFound := make(chan error, 2)
	group.Add(2)
	for _, note := range []string{"writer-a", "writer-b"} {
		go func(note string) {
			defer group.Done()
			input := fuelInput("2026-08-20T12:00:00Z", "101", "10", "full")
			input.Notes = note
			_, updateErr := service.Update(context.Background(), fixture.owner, createdVehicle.ID, created.ID, input, created.RowVersion)
			errorsFound <- updateErr
		}(note)
	}
	group.Wait()
	close(errorsFound)

	// Then exactly one writer commits and the other observes the row-version conflict.
	var successes, conflicts int
	for updateErr := range errorsFound {
		if updateErr == nil {
			successes++
			continue
		}
		if errors.Is(updateErr, store.ErrNotFound) {
			conflicts++
		}
	}
	require.Equal(t, 1, successes)
	require.Equal(t, 1, conflicts)

	// When distinct creates race on independent IDs.
	createErrors := make(chan error, 4)
	group.Add(4)
	for index := range 4 {
		go func(index int) {
			defer group.Done()
			input := fuelInput(time.Date(2026, 8, 21+index, 12, 0, 0, 0, time.UTC).Format(time.RFC3339), "110", "10", "full")
			input.ConfirmDuplicate = true
			_, createErr := service.Create(context.Background(), fixture.owner, createdVehicle.ID, input)
			createErrors <- createErr
		}(index)
	}
	group.Wait()
	close(createErrors)
	for createErr := range createErrors {
		require.NoError(t, createErr)
	}

	victim, err := service.Create(context.Background(), fixture.owner, createdVehicle.ID, fuelInput("2026-08-30T12:00:00Z", "130", "10", "full"))
	require.NoError(t, err)
	mutationErrors := make(chan error, 2)
	group.Add(2)
	go func() {
		defer group.Done()
		input := fuelInput("2026-08-30T12:00:00Z", "131", "10", "full")
		_, updateErr := service.Update(context.Background(), fixture.owner, createdVehicle.ID, victim.ID, input, victim.RowVersion)
		mutationErrors <- updateErr
	}()
	go func() {
		defer group.Done()
		_, deleteErr := service.Delete(context.Background(), fixture.owner, createdVehicle.ID, victim.ID, victim.RowVersion)
		mutationErrors <- deleteErr
	}()
	group.Wait()
	close(mutationErrors)
	var mutationSuccesses, mutationConflicts int
	for mutationErr := range mutationErrors {
		if mutationErr == nil {
			mutationSuccesses++
			continue
		}
		if errors.Is(mutationErr, store.ErrNotFound) {
			mutationConflicts++
		}
	}
	require.Equal(t, 1, mutationSuccesses)
	require.Equal(t, 1, mutationConflicts)
}

func TestFuelEntryService_postgres_missed_create_and_edit_on_odometer_vehicle(t *testing.T) {
	fixture := newStoreFixture(t)
	service := fuelentry.NewService(fixture.pool, fixedIntegrationClock)
	vehicleService := vehicle.NewService(fixture.pool, fixedIntegrationClock)
	createdVehicle, err := vehicleService.Create(context.Background(), fixture.owner, integrationVehicleInput())
	require.NoError(t, err)

	// Given an odometer vehicle, creating a missed entry preserves odometer distance and omits purchase fields.
	missedCreate := fuelentry.Input{
		OccurredAt:   time.Date(2026, 8, 20, 12, 0, 0, 0, time.UTC),
		FillStatus:   "missed",
		VehicleMode:  "odometer",
		Distance:     "100",
		DistanceUnit: "mi",
		Notes:        "Forgot receipt",
	}
	createdMissed, err := service.Create(context.Background(), fixture.owner, createdVehicle.ID, missedCreate)
	require.NoError(t, err)
	require.Equal(t, "missed", createdMissed.FillStatus)
	require.Equal(t, "100.000000", valueOrEmpty(createdMissed.DistanceInput))
	require.Nil(t, createdMissed.Volume)
	require.Nil(t, createdMissed.UnitPrice)
	require.Nil(t, createdMissed.Currency)

	// Given a populated full entry, editing it into a missed entry persists cleanly under PostgreSQL constraints.
	fullEntry, err := service.Create(context.Background(), fixture.owner, createdVehicle.ID, fuelInput("2026-08-21T12:00:00Z", "150", "10", "full"))
	require.NoError(t, err)
	missedEdit := fuelentry.Input{
		OccurredAt:   time.Date(2026, 8, 21, 12, 0, 0, 0, time.UTC),
		FillStatus:   "missed",
		VehicleMode:  "odometer",
		Distance:     "150",
		DistanceUnit: "mi",
		Notes:        "Converted to missed",
	}
	updatedMissed, err := service.Update(context.Background(), fixture.owner, createdVehicle.ID, fullEntry.ID, missedEdit, fullEntry.RowVersion)
	require.NoError(t, err)
	require.Equal(t, "missed", updatedMissed.FillStatus)
	require.Equal(t, "150.000000", valueOrEmpty(updatedMissed.DistanceInput))
	require.Nil(t, updatedMissed.Volume)
	require.Nil(t, updatedMissed.UnitPrice)
	require.Nil(t, updatedMissed.Currency)
	require.Greater(t, updatedMissed.RowVersion, fullEntry.RowVersion)

	page, err := service.ListByTag(context.Background(), fixture.owner, createdVehicle.ID, "", nil, 10)
	require.NoError(t, err)
	require.Len(t, page.Entries, 2)

	// Export CSV containing missed entries and verify it round-trips through csvio.Parse cleanly.
	var exported bytes.Buffer
	err = exporter.New(fixture.pool).Stream(
		context.Background(), fixture.owner, createdVehicle.ID,
		exporter.DateRange{
			From:  time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC),
			Until: time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC),
		},
		&exported,
	)
	require.NoError(t, err)
	var records []csvio.Record
	report, err := csvio.Parse(context.Background(), bytes.NewReader(exported.Bytes()), csvio.DefaultOptions(), func(rec csvio.Record) error {
		records = append(records, rec)
		return nil
	})
	require.NoError(t, err)
	require.Equal(t, 2, report.Rows)
	require.Len(t, records, 2)
	for _, rec := range records {
		require.Equal(t, csvio.FillMissed, rec.Status)
		require.Nil(t, rec.Volume)
		require.Nil(t, rec.UnitPrice)
		require.Equal(t, "USD", rec.Currency.String())
	}
}

func fuelInput(rawTime, distance, volume, status string) fuelentry.Input {
	at, err := time.Parse(time.RFC3339, rawTime)
	if err != nil {
		panic(err)
	}
	return fuelentry.Input{OccurredAt: at, FillStatus: status, VehicleMode: "odometer", Distance: distance, DistanceUnit: "mi", Volume: volume, VolumeUnit: "gal_us", UnitPrice: "3", Currency: "USD"}
}

func valueOrEmpty(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}
