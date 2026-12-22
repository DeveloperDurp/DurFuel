package statistics

import (
	"context"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"gitlab.com/fueltracker/fueltracker/internal/store"
	"gitlab.com/fueltracker/fueltracker/internal/vehicle"
)

type dashboardRepositoryFake struct {
	statisticsRepository
	entries []store.DashboardEntry
	calls   int
}

func (r *dashboardRepositoryFake) ListActiveVehicleEntries(
	_ context.Context, _ uuid.UUID,
) ([]store.DashboardEntry, error) {
	r.calls++
	return r.entries, nil
}

func TestService_DashboardSummary_batches_multiple_vehicles_and_computes_metrics(t *testing.T) {
	ownerID := uuid.New()
	commuterID := uuid.New()
	tripVanID := uuid.New()
	baselineID := uuid.New()
	partialID := uuid.New()
	missedID := uuid.New()
	emptyID := uuid.New()
	retiredID := uuid.New()
	epochID := uuid.New()

	vehicles := []vehicle.Vehicle{
		{
			ID: commuterID, OwnerID: ownerID, Nickname: "Commuter",
			Currency: vehicle.CurrencyUSD, DistanceUnit: vehicle.DistanceUnitMI,
			VolumeUnit: vehicle.VolumeUnitUSGallons, EconomyUnit: vehicle.EconomyDistancePerVolume,
			Mode: vehicle.TrackingModeOdometer,
		},
		{
			ID: tripVanID, OwnerID: ownerID, Nickname: "Trip Van",
			Currency: vehicle.CurrencyEUR, DistanceUnit: vehicle.DistanceUnitKM,
			VolumeUnit: vehicle.VolumeUnitL, EconomyUnit: vehicle.EconomyVolumePerDistance,
			Mode: vehicle.TrackingModeTrip,
		},
		{
			ID: baselineID, OwnerID: ownerID, Nickname: "Baseline Car",
			Currency: vehicle.CurrencyUSD, DistanceUnit: vehicle.DistanceUnitMI,
			VolumeUnit: vehicle.VolumeUnitUSGallons, EconomyUnit: vehicle.EconomyDistancePerVolume,
			Mode: vehicle.TrackingModeOdometer,
		},
		{
			ID: partialID, OwnerID: ownerID, Nickname: "Partial Car",
			Currency: vehicle.CurrencyUSD, DistanceUnit: vehicle.DistanceUnitMI,
			VolumeUnit: vehicle.VolumeUnitUSGallons, EconomyUnit: vehicle.EconomyDistancePerVolume,
			Mode: vehicle.TrackingModeOdometer,
		},
		{
			ID: missedID, OwnerID: ownerID, Nickname: "Missed Car",
			Currency: vehicle.CurrencyUSD, DistanceUnit: vehicle.DistanceUnitMI,
			VolumeUnit: vehicle.VolumeUnitUSGallons, EconomyUnit: vehicle.EconomyDistancePerVolume,
			Mode: vehicle.TrackingModeOdometer,
		},
		{
			ID: emptyID, OwnerID: ownerID, Nickname: "New Car",
			Currency: vehicle.CurrencyGBP, DistanceUnit: vehicle.DistanceUnitMI,
			VolumeUnit: vehicle.VolumeUnitImperialGallons, EconomyUnit: vehicle.EconomyDistancePerVolume,
			Mode: vehicle.TrackingModeOdometer,
		},
	}

	repo := &dashboardRepositoryFake{
		entries: []store.DashboardEntry{
			// Commuter: baseline 1000 mi, partial 1150 mi (5 gal), full 1300 mi (5 gal) => 300/10 = 30 mi/gal,
			// then full 1500 mi (10 gal) => 200/10 = 20 mi/gal.
			// Ratio-of-totals: (300 + 200) / (10 + 10) = 25 mi/gal (NOT arithmetic mean (30+20)/2=25 — let's use unequal volumes!).
			dashEntry(commuterID, epochID, "2026-08-01T10:00:00Z", "full", "odometer", "1000", "mi", "10", "gal_us", "3.50", "USD"),
			dashEntry(commuterID, epochID, "2026-08-05T10:00:00Z", "partial", "odometer", "1150", "mi", "5", "gal_us", "3.55", "USD"),
			dashEntry(commuterID, epochID, "2026-08-10T10:00:00Z", "full", "odometer", "1300", "mi", "5", "gal_us", "3.60", "USD"),
			dashEntry(commuterID, epochID, "2026-08-20T10:00:00Z", "full", "odometer", "1600", "mi", "15", "gal_us", "3.70", "USD"),
			// Trip van (volume_per_distance, km/l): baseline full + full (400 km / 40 L => 0.1 L/km).
			dashEntry(tripVanID, epochID, "2026-08-02T12:00:00Z", "full", "trip", "350", "km", "30", "l", "1.80", "EUR"),
			dashEntry(tripVanID, epochID, "2026-08-18T12:00:00Z", "full", "trip", "400", "km", "40", "l", "1.85", "EUR"),
			// Baseline only.
			dashEntry(baselineID, epochID, "2026-08-12T08:00:00Z", "full", "odometer", "5000", "mi", "11", "gal_us", "3.40", "USD"),
			// Partial only.
			dashEntry(partialID, epochID, "2026-08-13T08:00:00Z", "partial", "odometer", "6200", "mi", "4", "gal_us", "3.40", "USD"),
			// Missed marker reset.
			dashEntry(missedID, epochID, "2026-08-14T08:00:00Z", "missed", "none", "", "", "", "", "", ""),
			// Entry belonging to retired/unlisted vehicle must be ignored.
			dashEntry(retiredID, epochID, "2026-08-25T10:00:00Z", "full", "odometer", "99999", "mi", "12", "gal_us", "3.99", "USD"),
		},
	}

	summary, err := NewService(repo).DashboardSummary(context.Background(), ownerID, vehicles)
	require.NoError(t, err)
	require.Equal(t, 1, repo.calls, "dashboard summary must execute one batched query regardless of vehicle count")
	require.Equal(t, 9, summary.TotalEntries)
	require.NotNil(t, summary.LatestActivityAt)
	require.Equal(t, "2026-08-20", summary.LatestActivityAt.UTC().Format("2006-01-02"))

	// Commuter: interval 1 = 300 mi / 10 gal = 30; interval 2 = 300 mi / 15 gal = 20.
	// Ratio-of-totals = 600 mi / 25 gal = 24 (arithmetic mean would be 25).
	commuter := summary.Vehicles[commuterID]
	require.Equal(t, "ok", commuter.ChainStatus)
	require.Equal(t, 4, commuter.EntryCount)
	require.Equal(t, 2, commuter.ValidIntervalCount)
	require.Equal(t, "1600", commuter.LatestOdometer)
	require.Equal(t, "mi", commuter.LatestOdometerUnit)
	require.Equal(t, "24", commuter.AverageEconomy)
	require.Equal(t, "20", commuter.LastEconomy)
	require.NotNil(t, commuter.LatestFillAt)
	require.Equal(t, "2026-08-20", commuter.LatestFillAt.UTC().Format("2006-01-02"))

	// Trip van: volume_per_distance = 40 L / 400 km = 0.1 L/km.
	van := summary.Vehicles[tripVanID]
	require.Equal(t, "ok", van.ChainStatus)
	require.Empty(t, van.LatestOdometer)
	require.Equal(t, "400", van.LatestTrip)
	require.Equal(t, "km", van.LatestTripUnit)
	require.Equal(t, "0.1", van.AverageEconomy)
	require.Equal(t, "0.1", van.LastEconomy)

	// Baseline only.
	baseline := summary.Vehicles[baselineID]
	require.Equal(t, "baseline", baseline.ChainStatus)
	require.Equal(t, "Baseline only", baseline.ChainStatusLabel)
	require.Empty(t, baseline.AverageEconomy)
	require.Equal(t, "5000", baseline.LatestOdometer)

	// Partial only.
	partial := summary.Vehicles[partialID]
	require.Equal(t, "incomplete", partial.ChainStatus)
	require.Equal(t, "Awaiting full fill", partial.ChainStatusLabel)
	require.Empty(t, partial.AverageEconomy)

	// Missed marker only.
	missed := summary.Vehicles[missedID]
	require.Equal(t, "incomplete", missed.ChainStatus)
	require.Equal(t, "Reset after missed fill", missed.ChainStatusLabel)
	require.Empty(t, missed.AverageEconomy)
	require.Empty(t, missed.LatestOdometer)

	// Zero fill-ups.
	empty := summary.Vehicles[emptyID]
	require.Equal(t, "empty", empty.ChainStatus)
	require.Equal(t, "No fill-ups yet", empty.ChainStatusLabel)
	require.Nil(t, empty.LatestFillAt)
	require.Zero(t, empty.EntryCount)

	// Recent activity capped at 5 items, newest first, retired vehicle excluded.
	require.Len(t, summary.RecentActivity, 5)
	require.Equal(t, commuterID, summary.RecentActivity[0].VehicleID)
	require.Equal(t, "Commuter", summary.RecentActivity[0].VehicleNickname)
	require.Equal(t, "USD", *summary.RecentActivity[0].Currency)
	require.Equal(t, tripVanID, summary.RecentActivity[1].VehicleID)
	require.Equal(t, "EUR", *summary.RecentActivity[1].Currency)
}

func TestService_DashboardSummary_handles_empty_vehicles_and_zero_ratio_volume_per_distance(t *testing.T) {
	repo := &dashboardRepositoryFake{}
	service := NewService(repo)

	emptySummary, err := service.DashboardSummary(context.Background(), uuid.New(), nil)
	require.NoError(t, err)
	require.Zero(t, repo.calls, "no query should be issued when user has zero active vehicles")
	require.Empty(t, emptySummary.Vehicles)

	// Ensure displayEconomy does not panic on zero ratio with volume_per_distance.
	require.Equal(t, "0", displayEconomy("0", Request{
		DistanceUnit: "km", VolumeUnit: "l", EconomyUnit: "volume_per_distance",
	}))
}

func TestService_DashboardSummary_converts_odometer_unit_to_vehicle_display_unit(t *testing.T) {
	ownerID := uuid.New()
	vehicleID := uuid.New()
	epochID := uuid.New()

	repo := &dashboardRepositoryFake{
		entries: []store.DashboardEntry{
			dashEntry(vehicleID, epochID, "2026-08-01T10:00:00Z", "full", "odometer", "160.9344", "km", "10", "l", "1.50", "USD"),
		},
	}
	v := vehicle.Vehicle{
		ID: vehicleID, OwnerID: ownerID, Nickname: "Imported",
		Currency: vehicle.CurrencyUSD, DistanceUnit: vehicle.DistanceUnitMI,
		VolumeUnit: vehicle.VolumeUnitUSGallons, EconomyUnit: vehicle.EconomyDistancePerVolume,
		Mode: vehicle.TrackingModeOdometer,
	}

	summary, err := NewService(repo).DashboardSummary(context.Background(), ownerID, []vehicle.Vehicle{v})
	require.NoError(t, err)
	require.Equal(t, "100", summary.Vehicles[vehicleID].LatestOdometer)
	require.Equal(t, "mi", summary.Vehicles[vehicleID].LatestOdometerUnit)
}

func TestService_DashboardSummary_does_not_truncate_histories_over_1000_entries(t *testing.T) {
	ownerID := uuid.New()
	vehicleID := uuid.New()
	epochID := uuid.New()

	entries := make([]store.DashboardEntry, 0, 1005)
	start := time.Date(2024, 1, 1, 8, 0, 0, 0, time.UTC)
	for index := range 1005 {
		occurred := start.Add(time.Duration(index) * 12 * time.Hour).Format(time.RFC3339)
		odometer := 1000 + index*100
		entries = append(entries, dashEntry(
			vehicleID, epochID, occurred, "full", "odometer",
			strconv.Itoa(odometer), "mi", "5", "gal_us", "3.50", "USD",
		))
	}

	v := vehicle.Vehicle{
		ID: vehicleID, OwnerID: ownerID, Nickname: "High Mileage",
		Currency: vehicle.CurrencyUSD, DistanceUnit: vehicle.DistanceUnitMI,
		VolumeUnit: vehicle.VolumeUnitUSGallons, EconomyUnit: vehicle.EconomyDistancePerVolume,
		Mode: vehicle.TrackingModeOdometer,
	}
	repo := &dashboardRepositoryFake{entries: entries}

	summary, err := NewService(repo).DashboardSummary(context.Background(), ownerID, []vehicle.Vehicle{v})
	require.NoError(t, err)
	require.Equal(t, 1, repo.calls)
	require.Equal(t, 1005, summary.TotalEntries)
	require.Len(t, summary.RecentActivity, 5)

	vs := summary.Vehicles[vehicleID]
	require.Equal(t, 1005, vs.EntryCount)
	require.Equal(t, 1004, vs.ValidIntervalCount)
	require.Equal(t, "20", vs.AverageEconomy)
	require.Equal(t, "101400", vs.LatestOdometer)
}

func TestService_DashboardSummary_preserves_historical_economy_after_mode_change(t *testing.T) {
	ownerID := uuid.New()
	vehicleID := uuid.New()
	odometerEpoch := uuid.New()
	tripEpoch := uuid.New()

	// Vehicle originally tracked in odometer mode (valid 300 mi / 10 gal = 30 mi/US gal),
	// then switched to trip mode in a new epoch with only a baseline entry so far.
	repo := &dashboardRepositoryFake{
		entries: []store.DashboardEntry{
			dashEntry(vehicleID, odometerEpoch, "2026-07-01T10:00:00Z", "full", "odometer", "1000", "mi", "10", "gal_us", "3.40", "USD"),
			dashEntry(vehicleID, odometerEpoch, "2026-07-15T10:00:00Z", "full", "odometer", "1300", "mi", "10", "gal_us", "3.50", "USD"),
			dashEntry(vehicleID, tripEpoch, "2026-08-01T10:00:00Z", "full", "trip", "240", "mi", "8", "gal_us", "3.60", "USD"),
		},
	}
	v := vehicle.Vehicle{
		ID: vehicleID, OwnerID: ownerID, Nickname: "Switched Vehicle",
		Currency: vehicle.CurrencyUSD, DistanceUnit: vehicle.DistanceUnitMI,
		VolumeUnit: vehicle.VolumeUnitUSGallons, EconomyUnit: vehicle.EconomyDistancePerVolume,
		Mode: vehicle.TrackingModeTrip,
	}

	summary, err := NewService(repo).DashboardSummary(context.Background(), ownerID, []vehicle.Vehicle{v})
	require.NoError(t, err)
	vs := summary.Vehicles[vehicleID]
	require.Equal(t, "ok", vs.ChainStatus)
	require.Equal(t, 1, vs.ValidIntervalCount)
	require.Equal(t, "30", vs.AverageEconomy)
	require.Equal(t, "30", vs.LastEconomy)
	require.Equal(t, "240", vs.LatestTrip)
	require.Empty(t, vs.LatestOdometer)
}

func TestService_DashboardSummary_preserves_exact_precision_through_unit_conversion(t *testing.T) {
	ownerID := uuid.New()
	vehicleID := uuid.New()
	epochID := uuid.New()

	// 207 miles on 8 US gallons = exact 25.875 mi/US gal (intermediate 6-place km/L truncation gave 25.874999 -> 25.87).
	repo := &dashboardRepositoryFake{
		entries: []store.DashboardEntry{
			dashEntry(vehicleID, epochID, "2026-08-01T10:00:00Z", "full", "odometer", "1000", "mi", "10", "gal_us", "3.50", "USD"),
			dashEntry(vehicleID, epochID, "2026-08-10T10:00:00Z", "full", "odometer", "1207", "mi", "8", "gal_us", "3.50", "USD"),
		},
	}
	v := vehicle.Vehicle{
		ID: vehicleID, OwnerID: ownerID, Nickname: "Exact Check",
		Currency: vehicle.CurrencyUSD, DistanceUnit: vehicle.DistanceUnitMI,
		VolumeUnit: vehicle.VolumeUnitUSGallons, EconomyUnit: vehicle.EconomyDistancePerVolume,
		Mode: vehicle.TrackingModeOdometer,
	}

	summary, err := NewService(repo).DashboardSummary(context.Background(), ownerID, []vehicle.Vehicle{v})
	require.NoError(t, err)
	vs := summary.Vehicles[vehicleID]
	require.Equal(t, "25.875", vs.AverageEconomy)
	require.Equal(t, "25.875", vs.LastEconomy)
	require.NotNil(t, vs.AverageEconomyRat)
	require.Equal(t, "25.88", vs.AverageEconomyRat.FloatString(2))
}

func TestService_DashboardSummary_does_not_bridge_noncontiguous_epochs_across_missed_marker(t *testing.T) {
	ownerID := uuid.New()
	vehicleID := uuid.New()
	activeEpoch := uuid.New()

	// CSV-imported full fills have nil epoch_id; a manually backfilled missed marker carries the active epoch.
	// Grouping noncontiguous nil-epoch rows together would falsely compute an interval across the missed fill.
	repo := &dashboardRepositoryFake{
		entries: []store.DashboardEntry{
			dashEntry(vehicleID, uuid.Nil, "2026-08-01T10:00:00Z", "full", "odometer", "1000", "mi", "10", "gal_us", "3.40", "USD"),
			dashEntry(vehicleID, activeEpoch, "2026-08-10T10:00:00Z", "missed", "none", "", "", "", "", "", ""),
			dashEntry(vehicleID, uuid.Nil, "2026-08-20T10:00:00Z", "full", "odometer", "1300", "mi", "10", "gal_us", "3.50", "USD"),
		},
	}
	v := vehicle.Vehicle{
		ID: vehicleID, OwnerID: ownerID, Nickname: "Imported Sedan",
		Currency: vehicle.CurrencyUSD, DistanceUnit: vehicle.DistanceUnitMI,
		VolumeUnit: vehicle.VolumeUnitUSGallons, EconomyUnit: vehicle.EconomyDistancePerVolume,
		Mode: vehicle.TrackingModeOdometer,
	}

	summary, err := NewService(repo).DashboardSummary(context.Background(), ownerID, []vehicle.Vehicle{v})
	require.NoError(t, err)
	vs := summary.Vehicles[vehicleID]
	require.Equal(t, 3, vs.EntryCount)
	require.Zero(t, vs.ValidIntervalCount)
	require.Empty(t, vs.AverageEconomy)
	require.Empty(t, vs.LastEconomy)
	require.Nil(t, vs.AverageEconomyRat)
	require.Nil(t, vs.LastEconomyRat)
	require.NotEqual(t, "ok", vs.ChainStatus)
}

func dashEntry(
	vehicleID, epochID uuid.UUID,
	occurred, status, mode, distance, distUnit, volume, volUnit, price, currency string,
) store.DashboardEntry {
	at, err := time.Parse(time.RFC3339, occurred)
	if err != nil {
		panic(err)
	}
	opt := func(raw string) *string {
		if raw == "" {
			return nil
		}
		return &raw
	}
	return store.DashboardEntry{
		StatsInput: store.StatsInput{
			ID: uuid.New(), EpochID: epochID,
			OccurredAt: at, FillStatus: status, VehicleMode: mode,
			DistanceInput: opt(distance), DistanceUnit: opt(distUnit),
			Volume: opt(volume), VolumeUnit: opt(volUnit),
			UnitPrice: opt(price), Currency: opt(currency),
		},
		VehicleID: vehicleID,
	}
}
