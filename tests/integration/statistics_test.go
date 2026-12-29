package integration

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"gitlab.com/fueltracker/fueltracker/internal/fuelentry"
	"gitlab.com/fueltracker/fueltracker/internal/statistics"
	"gitlab.com/fueltracker/fueltracker/internal/ui"
	"gitlab.com/fueltracker/fueltracker/internal/vehicle"
)

func TestStatisticsService_postgres_report_is_bounded_and_refreshes_after_mutations(t *testing.T) {
	fixture := newStoreFixture(t)
	vehicleService := vehicle.NewService(fixture.pool, fixedIntegrationClock)
	createdVehicle, err := vehicleService.Create(context.Background(), fixture.owner, integrationVehicleInput())
	require.NoError(t, err)
	entryService := fuelentry.NewService(fixture.pool, fixedIntegrationClock)

	// Given a baseline before the requested range, a partial fill, a closing full fill, and a missed marker.
	_, err = entryService.Create(t.Context(), fixture.owner, createdVehicle.ID, fuelInput("2026-01-30T00:00:00Z", "50", "12", "full"))
	require.NoError(t, err)
	first, err := entryService.Create(context.Background(), fixture.owner, createdVehicle.ID, fuelInput("2026-01-31T23:30:00Z", "100", "10", "full"))
	require.NoError(t, err)
	_, err = entryService.Create(context.Background(), fixture.owner, createdVehicle.ID, fuelInput("2026-02-01T12:00:00Z", "105", "5", "partial"))
	require.NoError(t, err)
	ending, err := entryService.Create(context.Background(), fixture.owner, createdVehicle.ID, fuelInput("2026-02-02T12:00:00Z", "110", "5", "full"))
	require.NoError(t, err)
	var epochID uuid.UUID
	err = fixture.pool.Pool().QueryRow(context.Background(), "SELECT epoch_id FROM fuel_entries WHERE id=$1", first.ID).Scan(&epochID)
	require.NoError(t, err)
	_, err = fixture.pool.Pool().Exec(context.Background(), `INSERT INTO fuel_entries (id,user_id,vehicle_id,epoch_id,occurred_at,fill_status,vehicle_mode) VALUES ($1,$2,$3,$4,$5,'missed','none')`, uuid.New(), fixture.owner, createdVehicle.ID, epochID, time.Date(2026, 2, 3, 12, 0, 0, 0, time.UTC))
	require.NoError(t, err)

	_, err = entryService.Create(t.Context(), fixture.owner, createdVehicle.ID, fuelInput("2026-02-04T00:00:00Z", "130", "10", "full"))
	require.NoError(t, err)

	// When the report starts after the baseline and ends before later history.
	service := statistics.NewService(fixture.pool)
	request := statistics.Request{
		OwnerID: fixture.owner, VehicleID: createdVehicle.ID,
		From: time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC), Until: time.Date(2026, 2, 4, 0, 0, 0, 0, time.UTC),
		Location: time.UTC, Mode: statistics.ModeOdometer, DistanceUnit: "mi", VolumeUnit: "gal_us", EconomyUnit: "distance_per_volume",
	}
	inputs, err := fixture.pool.ListStatsInputs(t.Context(), request.OwnerID, request.VehicleID, request.From, request.Until)
	require.NoError(t, err)
	require.Len(t, inputs, 5)
	require.Equal(t, new("50.000000"), inputs[0].DistanceInput)
	require.Equal(t, request.VehicleID, inputs[0].VehicleID)
	require.Equal(t, epochID, inputs[0].EpochID)
	require.Equal(t, new("100.000000"), inputs[1].DistanceInput)
	require.Nil(t, inputs[4].DistanceInput)
	require.Nil(t, inputs[4].Volume)
	require.Nil(t, inputs[4].UnitPrice)
	require.True(t, inputs[4].OccurredAt.Before(request.Until))
	report, err := service.Report(context.Background(), request)

	// Then the capped predecessor window preserves the cross-period interval and excludes out-of-range rows.
	require.NoError(t, err)
	require.Equal(t, 1, report.Summary.FuelUpCount)
	require.Equal(t, "10", report.Summary.Distance)
	require.Equal(t, "30", report.Summary.Spend["USD"].Spend)
	require.Len(t, report.Chart.Points, 3)
	require.Len(t, report.Odometer, 2)
	require.NotContains(t, report.Gaps, "first_baseline")
	require.Len(t, report.Months, 1)
	require.True(t, report.Months[0].CrossesPeriod)
	require.Contains(t, report.Gaps, "missed_marker")

	// When the ending fill is edited, the report is recomputed from persisted source rows.
	_, err = fixture.pool.Pool().Exec(context.Background(), "UPDATE fuel_entries SET distance_input=120 WHERE id=$1", ending.ID)
	require.NoError(t, err)
	refreshed, err := service.Report(context.Background(), request)

	// Then the interval distance changes without patching an old derived ratio.
	require.NoError(t, err)
	require.Equal(t, "20", refreshed.Summary.Distance)

	// When the edited ending fill is deleted.
	_, err = fixture.pool.Pool().Exec(context.Background(), "DELETE FROM fuel_entries WHERE id=$1", ending.ID)
	require.NoError(t, err)
	deleted, err := service.Report(context.Background(), request)

	// Then no valid economy remains and the incomplete chain is explicit.
	require.NoError(t, err)
	require.Zero(t, deleted.Summary.FuelUpCount)
	require.Contains(t, deleted.Gaps, "partial_tail")
}

func TestStatisticsStore_postgres_caps_predecessor_history_at_1000_rows(t *testing.T) {
	fixture := newStoreFixture(t)
	vehicleService := vehicle.NewService(fixture.pool, fixedIntegrationClock)
	createdVehicle, err := vehicleService.Create(context.Background(), fixture.owner, integrationVehicleInput())
	require.NoError(t, err)
	var epochID uuid.UUID
	err = fixture.pool.Pool().QueryRow(context.Background(), "SELECT id FROM vehicle_calculation_epochs WHERE vehicle_id=$1 ORDER BY started_at LIMIT 1", createdVehicle.ID).Scan(&epochID)
	require.NoError(t, err)

	// Given 1001 entries before the requested range and one entry inside it.
	for index := range 1001 {
		at := time.Date(2020, 1, 1+index/24, index%24, 0, 0, 0, time.UTC)
		_, err = fixture.pool.Pool().Exec(context.Background(), `INSERT INTO fuel_entries (id,user_id,vehicle_id,epoch_id,occurred_at,fill_status,vehicle_mode,distance_input,distance_unit,volume,volume_unit,unit_price,currency) VALUES ($1,$2,$3,$4,$5,'full','odometer',$6,'mi',10,'gal_us',3,'USD')`, uuid.New(), fixture.owner, createdVehicle.ID, epochID, at, 100+index)
		require.NoError(t, err)
	}
	_, err = fixture.pool.Pool().Exec(context.Background(), `INSERT INTO fuel_entries (id,user_id,vehicle_id,epoch_id,occurred_at,fill_status,vehicle_mode,distance_input,distance_unit,volume,volume_unit,unit_price,currency) VALUES ($1,$2,$3,$4,'2026-01-01T00:00:00Z','full','odometer',1200,'mi',10,'gal_us',3,'USD')`, uuid.New(), fixture.owner, createdVehicle.ID, epochID)
	require.NoError(t, err)

	// When the bounded stats query is requested after the predecessor history.
	entries, err := fixture.pool.ListStatsInputs(context.Background(), fixture.owner, createdVehicle.ID, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC))

	// Then it returns exactly the capped predecessor window plus the requested row.
	require.NoError(t, err)
	require.Len(t, entries, 1001)
	require.Equal(t, "2020-01-01T01:00:00Z", entries[0].OccurredAt.UTC().Format(time.RFC3339))

	// The dashboard needs the entire history, unlike bounded reports.
	summary, err := statistics.NewService(fixture.pool).DashboardSummary(t.Context(), fixture.owner, []vehicle.Vehicle{createdVehicle})
	require.NoError(t, err)
	require.Equal(t, 1002, summary.TotalEntries)
	require.Len(t, summary.RecentActivity, 5)
	item := summary.Vehicles[createdVehicle.ID]
	require.Equal(t, 1002, item.EntryCount)
	require.Equal(t, "1200", item.LatestOdometer)
	require.Equal(t, "0.10989", item.AverageEconomy)
}

func TestStatisticsService_postgres_refreshes_through_fuelentry_update_and_delete(t *testing.T) {
	fixture := newStoreFixture(t)
	vehicleService := vehicle.NewService(fixture.pool, fixedIntegrationClock)
	createdVehicle, err := vehicleService.Create(context.Background(), fixture.owner, integrationVehicleInput())
	require.NoError(t, err)
	entryService := fuelentry.NewService(fixture.pool, fixedIntegrationClock)
	_, err = entryService.Create(context.Background(), fixture.owner, createdVehicle.ID, fuelInput("2026-01-01T12:00:00Z", "100", "10", "full"))
	require.NoError(t, err)
	ending, err := entryService.Create(context.Background(), fixture.owner, createdVehicle.ID, fuelInput("2026-02-01T12:00:00Z", "110", "10", "full"))
	require.NoError(t, err)
	_, err = entryService.Create(context.Background(), fixture.owner, createdVehicle.ID, fuelInput("2026-03-01T12:00:00Z", "130", "10", "full"))
	require.NoError(t, err)
	service := statistics.NewService(fixture.pool)
	request := statistics.Request{OwnerID: fixture.owner, VehicleID: createdVehicle.ID, From: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), Until: time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC), Location: time.UTC, Mode: statistics.ModeOdometer, DistanceUnit: "mi", VolumeUnit: "gal_us"}

	// Given a report with two valid intervals and a stable first baseline.
	before, err := service.Report(context.Background(), request)
	require.NoError(t, err)
	require.Equal(t, "10", before.Chart.Points[1].Distance)
	require.Equal(t, "20", before.Chart.Points[2].Distance)

	// When the real fuel-entry service updates the middle full entry.
	updated, err := entryService.Update(context.Background(), fixture.owner, createdVehicle.ID, ending.ID, fuelInput("2026-02-01T12:00:00Z", "115", "10", "full"), ending.RowVersion)
	require.NoError(t, err)
	afterUpdate, err := service.Report(context.Background(), request)

	// Then the affected interval and its following interval are recomputed.
	require.NoError(t, err)
	require.Equal(t, "15", afterUpdate.Chart.Points[1].Distance)
	require.Equal(t, "15", afterUpdate.Chart.Points[2].Distance)

	// When the real fuel-entry service deletes the middle entry.
	_, err = entryService.Delete(context.Background(), fixture.owner, createdVehicle.ID, ending.ID, updated.RowVersion)
	require.NoError(t, err)
	afterDelete, err := service.Report(context.Background(), request)

	// Then the remaining full entry becomes the sole valid interval and the baseline remains unchanged.
	require.NoError(t, err)
	require.Equal(t, "30", afterDelete.Chart.Points[1].Distance)
	require.Len(t, afterDelete.Chart.Points, 2)
	require.Equal(t, "2026-01-01", afterDelete.Chart.Points[0].Label)
}

func TestDashboardSummary_postgres_batches_active_vehicles_and_excludes_retired_and_foreign(t *testing.T) {
	fixture := newStoreFixture(t)
	vehicleService := vehicle.NewService(fixture.pool, fixedIntegrationClock)
	entryService := fuelentry.NewService(fixture.pool, fixedIntegrationClock)

	// Active vehicle 1: baseline + partial + closing full interval.
	v1Input := integrationVehicleInput()
	v1Input.Nickname = "Primary Wagon"
	v1, err := vehicleService.Create(context.Background(), fixture.owner, v1Input)
	require.NoError(t, err)
	_, err = entryService.Create(context.Background(), fixture.owner, v1.ID, fuelInput("2026-02-01T10:00:00Z", "1000", "10", "full"))
	require.NoError(t, err)
	_, err = entryService.Create(context.Background(), fixture.owner, v1.ID, fuelInput("2026-02-10T10:00:00Z", "1150", "5", "partial"))
	require.NoError(t, err)
	_, err = entryService.Create(context.Background(), fixture.owner, v1.ID, fuelInput("2026-02-20T10:00:00Z", "1300", "5", "full"))
	require.NoError(t, err)

	// Active vehicle 2: baseline only.
	v2Input := integrationVehicleInput()
	v2Input.Nickname = "Backup Sedan"
	v2, err := vehicleService.Create(context.Background(), fixture.owner, v2Input)
	require.NoError(t, err)
	_, err = entryService.Create(context.Background(), fixture.owner, v2.ID, fuelInput("2026-02-15T10:00:00Z", "500", "12", "full"))
	require.NoError(t, err)

	// Active vehicle 3: zero entries.
	v3Input := integrationVehicleInput()
	v3Input.Nickname = "Empty Truck"
	v3, err := vehicleService.Create(context.Background(), fixture.owner, v3Input)
	require.NoError(t, err)

	// Retired vehicle owned by same user: must be excluded by ListActiveVehicleEntries.
	retiredInput := integrationVehicleInput()
	retiredInput.Nickname = "Old Retired"
	retired, err := vehicleService.Create(context.Background(), fixture.owner, retiredInput)
	require.NoError(t, err)
	_, err = entryService.Create(context.Background(), fixture.owner, retired.ID, fuelInput("2026-02-25T10:00:00Z", "9000", "10", "full"))
	require.NoError(t, err)
	_, err = vehicleService.Retire(context.Background(), fixture.owner, retired.ID, retired.Version)
	require.NoError(t, err)

	// Foreign user's active vehicle: must be isolated by ownerID.
	foreign, err := vehicleService.Create(context.Background(), fixture.other, integrationVehicleInput())
	require.NoError(t, err)
	_, err = entryService.Create(context.Background(), fixture.other, foreign.ID, fuelInput("2026-02-26T10:00:00Z", "8000", "10", "full"))
	require.NoError(t, err)

	// Verify raw store query excludes retired and foreign entries in one call.
	batched, err := fixture.pool.ListActiveVehicleEntries(context.Background(), fixture.owner)
	require.NoError(t, err)
	require.Len(t, batched, 4)

	activeVehicles, err := vehicleService.ListActive(context.Background(), fixture.owner)
	require.NoError(t, err)
	require.Len(t, activeVehicles, 3)

	statsService := statistics.NewService(fixture.pool)
	summary, err := statsService.DashboardSummary(context.Background(), fixture.owner, activeVehicles)
	require.NoError(t, err)
	require.Equal(t, 4, summary.TotalEntries)
	require.Len(t, summary.RecentActivity, 4)
	require.Equal(t, v1.ID, summary.RecentActivity[0].VehicleID)

	s1 := summary.Vehicles[v1.ID]
	require.Equal(t, "ok", s1.ChainStatus)
	require.Equal(t, "1300", s1.LatestOdometer)
	require.Equal(t, "30", s1.AverageEconomy)
	require.Equal(t, "30", s1.LastEconomy)
	require.Equal(t, "30", ui.FormatEconomyMeasure(s1.AverageEconomy, s1.AverageEconomyRat, ""))

	s2 := summary.Vehicles[v2.ID]
	require.Equal(t, "baseline", s2.ChainStatus)
	require.Equal(t, "500", s2.LatestOdometer)
	require.Empty(t, s2.AverageEconomy)

	s3 := summary.Vehicles[v3.ID]
	require.Equal(t, "empty", s3.ChainStatus)
	require.Nil(t, s3.LatestFillAt)

	// Confirming a tracking mode change on v1 must preserve its historical valid economy.
	switched, err := vehicleService.ChangeMode(context.Background(), fixture.owner, v1.ID, "trip", true, v1.Version)
	require.NoError(t, err)
	afterSwitch, err := statsService.DashboardSummary(context.Background(), fixture.owner, []vehicle.Vehicle{switched})
	require.NoError(t, err)
	require.Equal(t, "ok", afterSwitch.Vehicles[v1.ID].ChainStatus)
	require.Equal(t, "30", afterSwitch.Vehicles[v1.ID].AverageEconomy)
}
