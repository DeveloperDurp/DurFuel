package statistics

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"gitlab.com/fueltracker/fueltracker/internal/store"
)

type statisticsRepository struct {
	query   Request
	entries []store.StatsInput
}

func (r *statisticsRepository) ListStatsInputs(
	_ context.Context, _ uuid.UUID, _ uuid.UUID, from, until time.Time,
) ([]store.StatsInput, error) {
	r.query.From, r.query.Until = from, until
	return r.entries, nil
}

func TestService_report_uses_ratio_of_totals_and_separates_currency(t *testing.T) {
	// Given two valid intervals with different fuel volumes and currencies.
	repository := &statisticsRepository{entries: []store.StatsInput{
		statsInput(t, "2026-01-01T12:00:00Z", "100", "10", "full", "3", "USD"),
		statsInput(t, "2026-01-10T12:00:00Z", "110", "10", "full", "4", "USD"),
		statsInput(t, "2026-01-20T12:00:00Z", "140", "15", "full", "5", "EUR"),
	}}

	// When the report is requested for the complete history.
	service := NewService(repository)
	report, err := service.Report(context.Background(), Request{
		OwnerID: uuid.New(), VehicleID: uuid.New(), From: date("2026-01-01"), Until: date("2026-02-01"),
		Location: time.UTC, Mode: ModeOdometer, RollingWindow: 30 * 24 * time.Hour,
		DistanceUnit: "mi", VolumeUnit: "gal_us", EconomyUnit: "distance_per_volume",
	})

	// Then aggregate economy is a ratio of totals and money never crosses currencies.
	require.NoError(t, err)
	require.Equal(t, "1.6", report.Summary.AverageEconomy)
	require.Equal(t, 2, report.Summary.FuelUpCount)
	require.Equal(t, "40", report.Summary.Spend["USD"].Spend)
	require.Equal(t, "75", report.Summary.Spend["EUR"].Spend)
	require.Equal(t, "4", report.Summary.Spend["USD"].AveragePrice)
	require.Equal(t, "4", report.Summary.Spend["USD"].CostPerDistance)
	require.Len(t, report.Chart.Points, 3)
	require.Len(t, report.Months, 1)
	require.Equal(t, "1.6", report.Months[0].Economy)
	require.Equal(t, map[string]string{"USD": "40", "EUR": "75"}, report.Months[0].Spend)
	require.Len(t, report.Rolling, 3)
	require.Equal(t, "1.6", report.Rolling[2].Value)
}

func TestReportBoundsKeepAnchorWithoutCountingHistory(t *testing.T) {
	repo := &statisticsRepository{entries: []store.StatsInput{
		statsInput(t, "2026-01-01T00:00:00Z", "100", "10", "full", "1", "EUR"),
		statsInput(t, "2026-01-31T00:00:00Z", "200", "5", "full", "2", "EUR"),
		statsInput(t, "2026-02-01T00:00:00Z", "407", "8", "full", "3.25", "USD"),
		statsInput(t, "2026-03-01T00:00:00Z", "450", "10", "full", "1", "EUR"),
	}}
	report, err := NewService(repo).Report(t.Context(), Request{
		VehicleID: uuid.New(), From: date("2026-02-01"), Until: date("2026-03-01"),
		RollingWindow: 30 * 24 * time.Hour, DistanceUnit: "mi", VolumeUnit: "gal_us",
		Location: mustLocation("America/New_York"),
	})
	require.NoError(t, err)
	require.Equal(t, 1, report.Summary.FuelUpCount)
	require.Equal(t, "207", report.Summary.Distance)
	require.Equal(t, "25.875", report.Summary.AverageEconomy)
	require.NotContains(t, report.Summary.Spend, "EUR")
	require.Empty(t, report.Gaps)
	require.Len(t, report.Months, 1)
	require.Equal(t, "2026-01", report.Months[0].Label)
	for _, series := range [][]Point{report.Chart.Points, report.Rolling, report.Odometer} {
		require.Len(t, series, 1)
		require.Equal(t, "2026-01-31", series[0].Label)
	}
	require.Equal(t, "25.875", report.Rolling[0].Value)
	require.Equal(t, "407", report.Odometer[0].Value)
}

func TestReportMetricAndImperialUnits(t *testing.T) {
	rows := []store.StatsInput{
		statsInput(t, "2026-01-01T00:00:00Z", "16093.44", "10", "full", "3", "USD"),
		statsInput(t, "2026-01-02T00:00:00Z", "10100", "10", "full", "3", "USD"),
	}
	rows[0].DistanceUnit = stringPtr("km")
	service := NewService(&statisticsRepository{entries: rows})
	req := Request{VehicleID: uuid.New(), From: date("2026-01-01"), Until: date("2026-02-01"), EconomyUnit: "volume_per_distance"}
	report, err := service.Report(t.Context(), req)
	require.NoError(t, err)
	require.Len(t, report.Odometer, 2)
	require.Len(t, report.Months, 1)
	require.Equal(t, "16254.3744", report.Odometer[1].Value)
	require.Equal(t, "160.9344", report.Summary.Distance)
	require.Equal(t, "37.854118", report.Summary.Fuel)
	require.Equal(t, "0.235215", report.Months[0].Economy)
	req.DistanceUnit, req.VolumeUnit = "mi", "gal_imp"
	report, err = service.Report(t.Context(), req)
	require.NoError(t, err)
	require.Equal(t, "10000", report.Odometer[0].Value)
	require.Equal(t, "100", report.Summary.Distance)
	require.Equal(t, "0.083267", report.Months[0].Economy)
}

func TestReportEmptyOptionalFields(t *testing.T) {
	row := statsInput(t, "2026-01-01T00:00:00Z", "", "", "missed", "", "")
	report, err := NewService(&statisticsRepository{entries: []store.StatsInput{row}}).Report(t.Context(), Request{
		VehicleID: uuid.New(), From: date("2026-01-01"), Until: date("2026-02-01"),
	})
	require.NoError(t, err)
	require.Empty(t, report.Odometer)
	require.Equal(t, []string{"missed_marker"}, report.Gaps)
}

func TestService_report_labels_gaps_and_cross_period_intervals(t *testing.T) {
	// Given a full interval ending in a different month from its baseline and a missed marker.
	repository := &statisticsRepository{entries: []store.StatsInput{
		statsInput(t, "2026-01-31T23:30:00-05:00", "100", "10", "full", "3", "USD"),
		statsInput(t, "2026-02-01T00:30:00-05:00", "110", "10", "full", "3", "USD"),
		statsInput(t, "2026-02-01T12:00:00-05:00", "120", "10", "full", "3", "USD"),
		statsInput(t, "2026-02-02T00:30:00-05:00", "0", "0", "missed", "0", "USD"),
	}}

	// When the report is requested in the vehicle timezone.
	service := NewService(repository)
	report, err := service.Report(context.Background(), Request{
		OwnerID: uuid.New(), VehicleID: uuid.New(), From: date("2026-01-01"), Until: date("2026-03-01"),
		Location: mustLocation("America/New_York"), Mode: ModeOdometer, DistanceUnit: "mi", VolumeUnit: "gal_us",
	})

	// Then the interval belongs to the ending-full month and the broken chain is explicit.
	require.NoError(t, err)
	require.Len(t, report.Months, 1)
	require.Equal(t, "2026-02", report.Months[0].Label)
	require.True(t, report.Months[0].CrossesPeriod)
	require.Contains(t, report.Gaps, "missed_marker")
	require.Equal(t, "missed_marker", report.Chart.Points[3].Gap)
}

func TestService_report_rejects_unbounded_or_empty_range(t *testing.T) {
	// Given a request without a bounded half-open date range.
	service := NewService(&statisticsRepository{})

	// When the report is requested.
	_, err := service.Report(context.Background(), Request{OwnerID: uuid.New(), VehicleID: uuid.New()})

	// Then the boundary rejects it before querying storage.
	require.ErrorIs(t, err, ErrInvalidRange)
}

func TestService_report_returns_empty_history_without_series(t *testing.T) {
	// Given a valid report range with no authoritative entries.
	service := NewService(&statisticsRepository{})

	// When the empty history is requested.
	report, err := service.Report(context.Background(), Request{
		OwnerID: uuid.New(), VehicleID: uuid.New(), From: date("2026-01-01"), Until: date("2026-02-01"),
		Location: time.UTC, Mode: ModeOdometer, DistanceUnit: "mi", VolumeUnit: "gal_us",
	})

	// Then the report is an explicit empty projection.
	require.NoError(t, err)
	require.Equal(t, "0", report.Summary.AverageEconomy)
	require.Zero(t, report.Summary.FuelUpCount)
	require.Empty(t, report.Chart.Points)
}

func TestService_report_marks_one_entry_as_baseline(t *testing.T) {
	// Given one full entry with no preceding full baseline.
	repository := &statisticsRepository{entries: []store.StatsInput{
		statsInput(t, "2026-01-10T12:00:00Z", "100", "10", "full", "3", "USD"),
	}}

	// When the report is requested.
	report, err := NewService(repository).Report(context.Background(), Request{
		OwnerID: uuid.New(), VehicleID: uuid.New(), From: date("2026-01-01"), Until: date("2026-02-01"),
		Location: time.UTC, Mode: ModeOdometer, DistanceUnit: "mi", VolumeUnit: "gal_us",
	})

	// Then the baseline has no economy or valid fuel-up total and carries its gap label.
	require.NoError(t, err)
	require.Equal(t, "0", report.Summary.AverageEconomy)
	require.Zero(t, report.Summary.FuelUpCount)
	require.Len(t, report.Chart.Points, 1)
	require.Equal(t, "first_baseline", report.Chart.Points[0].Gap)
}

func TestService_report_uses_DST_local_midnight_boundary(t *testing.T) {
	// Given an interval ending after the New York spring-forward transition.
	location := mustLocation("America/New_York")
	repository := &statisticsRepository{entries: []store.StatsInput{
		statsInput(t, "2026-03-07T23:30:00-05:00", "100", "10", "full", "3", "USD"),
		statsInput(t, "2026-03-08T03:30:00-04:00", "110", "10", "full", "3", "USD"),
	}}

	// When the report is projected in the real vehicle timezone.
	report, err := NewService(repository).Report(context.Background(), Request{
		OwnerID: uuid.New(), VehicleID: uuid.New(), From: time.Date(2026, 3, 7, 0, 0, 0, 0, location), Until: time.Date(2026, 3, 9, 0, 0, 0, 0, location),
		Location: location, Mode: ModeOdometer, DistanceUnit: "mi", VolumeUnit: "gal_us",
	})

	// Then local date labeling follows the ending event across the DST boundary.
	require.NoError(t, err)
	require.Equal(t, "2026-03-08", report.Chart.Points[1].Label)
	require.Equal(t, "2026-03", report.Months[0].Label)
}

func statsInput(t *testing.T, occurred, distance, volume, status, price, currency string) store.StatsInput {
	t.Helper()
	at, err := time.Parse(time.RFC3339, occurred)
	require.NoError(t, err)
	return store.StatsInput{
		ID: uuid.New(), OccurredAt: at, FillStatus: status, VehicleMode: "odometer",
		DistanceInput: &distance, DistanceUnit: stringPtr("mi"), Volume: &volume, VolumeUnit: stringPtr("gal_us"),
		UnitPrice: &price, Currency: stringPtr(currency), EpochID: uuid.MustParse("00000000-0000-0000-0000-000000000016"),
	}
}

func date(value string) time.Time {
	at, err := time.Parse("2006-01-02", value)
	if err != nil {
		panic(err)
	}
	return at
}

func mustLocation(value string) *time.Location {
	location, err := time.LoadLocation(value)
	if err != nil {
		panic(err)
	}
	return location
}

func stringPtr(value string) *string { return &value }

func TestReportUsesStoredModeAcrossEpochs(t *testing.T) {
	rows := []store.StatsInput{
		statsInput(t, "2026-01-01T00:00:00Z", "100", "10", "full", "1", "USD"),
		statsInput(t, "2026-01-02T00:00:00Z", "160", "10", "full", "1", "USD"),
		statsInput(t, "2026-01-03T00:00:00Z", "30", "10", "full", "1", "USD"),
		statsInput(t, "2026-01-04T00:00:00Z", "70", "5", "partial", "1", "USD"),
		statsInput(t, "2026-01-05T00:00:00Z", "90", "5", "full", "1", "USD"),
	}
	trip := uuid.New()
	for i := 2; i < len(rows); i++ {
		rows[i].VehicleMode, rows[i].EpochID = "trip", trip
	}
	report, err := NewService(&statisticsRepository{entries: rows}).Report(t.Context(), Request{
		From: date("2026-01-01"), Until: date("2026-02-01"), DistanceUnit: "mi", VolumeUnit: "gal_us",
	})
	require.NoError(t, err)
	require.Equal(t, 2, report.Summary.FuelUpCount)
	require.Equal(t, "220", report.Summary.Distance)
	require.Equal(t, "11", report.Summary.AverageEconomy)
	require.Len(t, report.Odometer, 2)
}
