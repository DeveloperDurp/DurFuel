package ui_test

import (
	"bytes"
	"context"
	"math/big"
	"strings"
	"testing"
	"time"

	"github.com/a-h/templ"
	"github.com/google/uuid"

	"gitlab.com/fueltracker/fueltracker/internal/account"
	"gitlab.com/fueltracker/fueltracker/internal/fuelentry"
	"gitlab.com/fueltracker/fueltracker/internal/importer"
	"gitlab.com/fueltracker/fueltracker/internal/security"
	"gitlab.com/fueltracker/fueltracker/internal/statistics"
	"gitlab.com/fueltracker/fueltracker/internal/store"
	"gitlab.com/fueltracker/fueltracker/internal/ui"
	"gitlab.com/fueltracker/fueltracker/internal/vehicle"
)

func TestFullPages_enforce_strict_CSP_and_shared_shell(t *testing.T) {
	vehicleID := uuid.New()
	entryID := uuid.New()
	now := time.Date(2026, 8, 24, 9, 0, 0, 0, time.UTC)
	makeName := "Subaru"
	modelName := "Outback"
	year := 2022
	distance := "28420"
	distUnit := "mi"
	volume := "13.20"
	volUnit := "gal_us"
	price := "3.49"
	currency := "USD"
	notes := "Baseline tank"

	sampleVehicle := vehicle.Vehicle{
		ID:           vehicleID,
		Nickname:     "Daily Commuter",
		Make:         &makeName,
		Model:        &modelName,
		Year:         &year,
		Currency:     vehicle.CurrencyUSD,
		DistanceUnit: vehicle.DistanceUnit("mi"),
		VolumeUnit:   vehicle.VolumeUnit("gal_us"),
		Mode:         vehicle.TrackingModeOdometer,
		Version:      1,
	}
	sampleEntry := &fuelentry.Entry{
		Entry: store.Entry{
			ID:            entryID,
			VehicleID:     vehicleID,
			OccurredAt:    now,
			FillStatus:    "full",
			VehicleMode:   "odometer",
			DistanceInput: &distance,
			DistanceUnit:  &distUnit,
			Volume:        &volume,
			VolumeUnit:    &volUnit,
			UnitPrice:     &price,
			Currency:      &currency,
			Notes:         &notes,
			Tags:          []string{"commute", "highway"},
			RowVersion:    2,
		},
	}

	cases := []struct {
		component templ.Component
		name      string
		wantNav   bool
	}{
		{name: "landing", component: ui.LandingPage("csrf-1"), wantNav: false},
		{name: "signup", component: ui.SignupPage(ui.AuthPageProps{CSRF: "csrf-1"}), wantNav: false},
		{name: "login", component: ui.LoginPage(ui.AuthPageProps{CSRF: "csrf-1"}), wantNav: false},
		{name: "forgot", component: ui.ForgotPage(ui.AuthPageProps{CSRF: "csrf-1"}), wantNav: false},
		{name: "reset", component: ui.ResetPage(ui.AuthPageProps{CSRF: "csrf-1", Token: "tok"}), wantNav: false},
		{name: "message", component: ui.MessagePage(ui.MessagePageProps{Title: "Verified", CSRF: "csrf-1", Message: "OK"}), wantNav: false},
		{name: "error", component: ui.ErrorPage(ui.ErrorPageProps{Title: "Error", CSRF: "csrf-1", Error: "Nope"}), wantNav: false},
		{name: "dashboard", component: ui.DashboardPage(ui.DashboardPageProps{CSRF: "csrf-1", Vehicles: []vehicle.Vehicle{sampleVehicle}}), wantNav: true},
		{name: "vehicles", component: ui.VehiclesPage(ui.VehiclesPageProps{CSRF: "csrf-1", Vehicles: []vehicle.Vehicle{sampleVehicle}}), wantNav: true},
		{name: "vehicle-form", component: ui.VehicleFormPage(ui.VehicleFormPageProps{Title: "Edit vehicle", CSRF: "csrf-1", Vehicle: sampleVehicle, IsEdit: true}), wantNav: true},
		{name: "fuel-history", component: ui.FuelHistoryPage(ui.FuelHistoryProps{Title: "Fuel history", CSRF: "csrf-1", VehicleID: vehicleID, Tag: "commute", AvailableTags: []string{"commute", "highway"}, Entries: []fuelentry.Entry{*sampleEntry}}), wantNav: true},
		{name: "fuel-form", component: ui.FuelEntryFormPage(ui.FuelEntryFormProps{Title: "Add fuel entry", CSRF: "csrf-1", VehicleID: vehicleID, AvailableTags: []string{"commute", "highway"}, Form: ui.FuelFormValues{VehicleMode: "odometer", FillStatus: "full", Tags: "commute, highway"}}), wantNav: true},
		{name: "fuel-detail", component: ui.FuelEntryDetailPage(ui.FuelEntryDetailProps{Title: "Detail", CSRF: "csrf-1", VehicleID: vehicleID, Entry: sampleEntry}), wantNav: true},
		{name: "fuel-delete", component: ui.FuelEntryDeletePage(ui.FuelEntryDetailProps{Title: "Delete", CSRF: "csrf-1", VehicleID: vehicleID, Entry: sampleEntry}), wantNav: true},
		{name: "fuel-impact", component: ui.FuelEntryImpactPage(ui.FuelEntryImpactProps{Title: "Updated", CSRF: "csrf-1", VehicleID: vehicleID, Flash: "Deleted"}), wantNav: true},
		{name: "statistics", component: ui.StatisticsPage(ui.StatisticsPageProps{CSRF: "csrf-1", VehicleID: vehicleID, Query: statistics.Request{From: now, Until: now, DistanceUnit: "km", VolumeUnit: "l", EconomyUnit: "distance_per_volume"}, Payload: "{}"}), wantNav: true},
		{name: "csv", component: ui.CSVPage(ui.CSVPageProps{Title: "Import and export", CSRF: "csrf-1", VehicleID: vehicleID, Preview: &importer.Preview{Batch: store.ImportBatch{ID: uuid.New(), Filename: "records.csv", ExpiresAt: &now, RowVersion: 1}, RowCount: 2}}), wantNav: true},
		{name: "sessions", component: ui.SessionsPage(ui.SessionsPageProps{CSRF: "csrf-1", Sessions: []account.Session{{ID: uuid.New(), CreatedAt: now, ExpiresAt: now.Add(time.Hour)}}}), wantNav: true},
		{name: "tokens", component: ui.TokensPage(ui.TokensPageProps{Title: "Personal access tokens", CSRF: "csrf-1", Secret: "ft_pat_example", Tokens: []security.PATRecord{{ID: "1", Name: "CLI", Scopes: []security.Scope{security.ScopeVehiclesRead}}}}), wantNav: true},
		{name: "api-docs", component: ui.APIDocsPage(ui.APIDocsPageProps{CSRF: "csrf-1", Digest: "abc123", ShowNav: false}), wantNav: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			if err := tc.component.Render(context.Background(), &buf); err != nil {
				t.Fatalf("render %s: %v", tc.name, err)
			}
			html := buf.String()

			for _, required := range []string{
				`<link rel="stylesheet" href="/styles.css">`,
				`<script src="/theme.js"></script>`,
				`<script src="/app.js" defer></script>`,
				`<meta name="csrf-token" content="csrf-1">`,
				`x-data="fueltrackerShell"`,
				`x-data="themeSwitcher"`,
			} {
				if !strings.Contains(html, required) {
					t.Errorf("%s missing %q", tc.name, required)
				}
			}

			for _, forbidden := range []string{
				"<style>",
				` style="`,
				"status !== ",
				"submitting = true",
				"!submitting",
			} {
				if strings.Contains(html, forbidden) {
					t.Errorf("%s contains CSP-unsafe or legacy pattern %q", tc.name, forbidden)
				}
			}

			if tc.wantNav && !strings.Contains(html, `aria-label="Primary"`) {
				t.Errorf("%s expected primary navigation", tc.name)
			}
		})
	}
}

func TestFormatDecimal_limits_display_to_two_decimal_places(t *testing.T) {
	cases := []struct {
		input string
		want  string
	}{
		{input: "", want: "—"},
		{input: "28420", want: "28420"},
		{input: "28420.000000", want: "28420"},
		{input: "12.65", want: "12.65"},
		{input: "12.654321", want: "12.65"},
		{input: "12.656789", want: "12.66"},
		{input: "1.500001", want: "1.5"},
		{input: "0.399999", want: "0.4"},
		{input: "-0.0001", want: "0"},
		{input: "not-a-number", want: "not-a-number"},
	}
	for _, tc := range cases {
		if got := ui.FormatDecimal(tc.input); got != tc.want {
			t.Errorf("FormatDecimal(%q) = %q, want %q", tc.input, got, tc.want)
		}
	}
}

func TestFuelHistoryQuery_and_RoundReportForDisplay(t *testing.T) {
	q := ui.FuelHistoryQuery("cur+1/2=", "partial", "odometer")
	if !strings.Contains(q, "cursor=cur%2B1%2F2%3D") || !strings.Contains(q, "status=partial") || !strings.Contains(q, "mode=odometer") {
		t.Fatalf("unexpected encoded query: %q", q)
	}
	qt := ui.FuelHistoryQueryWithTag("cur1", "full", "odometer", "road trip")
	if !strings.Contains(qt, "tag=road+trip") || !strings.Contains(qt, "cursor=cur1") {
		t.Fatalf("unexpected tagged query: %q", qt)
	}

	report := statistics.Report{
		Summary: statistics.Summary{
			AverageEconomy: "10.075",
			Distance:       "100.005",
			Fuel:           "12.345",
			Spend: map[string]statistics.CurrencySummary{
				"USD": {Spend: "44.915", AveragePrice: "3.555", CostPerDistance: "0.085"},
			},
		},
		Chart: statistics.ChartSeries{
			Points: []statistics.Point{{Label: "2026-08-24", Value: "10.075", Distance: "100.005", Fuel: "12.345"}},
		},
		Table: statistics.AccessibleTable{
			Rows: []statistics.Point{{Label: "2026-08-24", Value: "10.075", Distance: "100.005", Fuel: "12.345"}},
		},
	}
	rounded := ui.RoundReportForDisplay(report)
	if rounded.Chart.Points[0].Value != "10.08" || rounded.Table.Rows[0].Value != "10.08" {
		t.Fatalf("chart/table rounding mismatch: chart=%q table=%q", rounded.Chart.Points[0].Value, rounded.Table.Rows[0].Value)
	}
	if rounded.Summary.Spend["USD"].AveragePrice != "3.56" {
		t.Fatalf("spend rounding = %q, want 3.56", rounded.Summary.Spend["USD"].AveragePrice)
	}
}

func TestDashboardPage_renders_vehicle_metrics_edge_states_and_recent_activity(t *testing.T) {
	commuterID := uuid.New()
	tripID := uuid.New()
	emptyID := uuid.New()
	entryID := uuid.New()
	filledAt := time.Date(2026, 8, 24, 9, 0, 0, 0, time.UTC)
	dist, distUnit := "28420", "mi"
	vol, volUnit := "11.50", "gal_us"
	price, curr := "3.49", "USD"

	props := ui.DashboardPageProps{
		CSRF: "csrf-1",
		Vehicles: []vehicle.Vehicle{
			{
				ID: commuterID, Nickname: "Daily Commuter", Currency: vehicle.CurrencyUSD,
				DistanceUnit: vehicle.DistanceUnitMI, VolumeUnit: vehicle.VolumeUnitUSGallons,
				EconomyUnit: vehicle.EconomyDistancePerVolume, Mode: vehicle.TrackingModeOdometer,
			},
			{
				ID: tripID, Nickname: "Workshop Van", Currency: vehicle.CurrencyEUR,
				DistanceUnit: vehicle.DistanceUnitKM, VolumeUnit: vehicle.VolumeUnitL,
				EconomyUnit: vehicle.EconomyDistancePerVolume, Mode: vehicle.TrackingModeTrip,
			},
			{
				ID: emptyID, Nickname: "Spare Hatch", Currency: vehicle.CurrencyGBP,
				DistanceUnit: vehicle.DistanceUnitMI, VolumeUnit: vehicle.VolumeUnitImperialGallons,
				EconomyUnit: vehicle.EconomyDistancePerVolume, Mode: vehicle.TrackingModeOdometer,
			},
		},
		Summary: statistics.DashboardSummary{
			TotalEntries:     4,
			LatestActivityAt: &filledAt,
			Vehicles: map[uuid.UUID]statistics.VehicleSummary{
				commuterID: {
					VehicleID: commuterID, EntryCount: 3, ValidIntervalCount: 1,
					LatestFillAt: &filledAt, LatestOdometer: "28420.000000", LatestOdometerUnit: "mi",
					AverageEconomy: "27.826087", LastEconomy: "28.124", ChainStatus: "ok",
				},
				tripID: {
					VehicleID: tripID, EntryCount: 1, LatestFillAt: &filledAt,
					LatestTrip: "420.500", LatestTripUnit: "km",
					ChainStatus: "baseline", ChainStatusLabel: "Baseline only",
				},
				emptyID: {
					VehicleID: emptyID, ChainStatus: "empty", ChainStatusLabel: "No fill-ups yet",
				},
			},
			RecentActivity: []statistics.RecentActivityItem{
				{
					EntryID: entryID, VehicleID: commuterID, VehicleNickname: "Daily Commuter",
					OccurredAt: filledAt, FillStatus: "full", VehicleMode: "odometer",
					Distance: &dist, DistanceUnit: &distUnit, Volume: &vol, VolumeUnit: &volUnit,
					UnitPrice: &price, Currency: &curr,
				},
			},
		},
	}

	var buf bytes.Buffer
	if err := ui.DashboardPage(props).Render(context.Background(), &buf); err != nil {
		t.Fatalf("render dashboard: %v", err)
	}
	html := buf.String()
	for _, want := range []string{
		"28420 mi",
		"27.83 mi/US gal",
		"28.12 mi/US gal",
		"Latest trip",
		"420.5 km",
		"Baseline only",
		"No fill-ups yet",
		"Recent activity",
		`class="stat__value num"`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("dashboard HTML missing %q", want)
		}
	}
	for _, forbidden := range []string{"<style>", ` style="`} {
		if strings.Contains(html, forbidden) {
			t.Errorf("dashboard HTML contains CSP-unsafe %q", forbidden)
		}
	}

	// Verify exact rational display rounding (207/8 = 25.875 -> 25.88) and unavailable state.
	exactRat := big.NewRat(207, 8)
	if got := ui.FormatEconomyMeasure("", exactRat, "mi/US gal"); got != "25.88 mi/US gal" {
		t.Errorf("FormatEconomyMeasure(207/8) = %q, want 25.88 mi/US gal", got)
	}

	var degradedBuf bytes.Buffer
	err := ui.DashboardPage(ui.DashboardPageProps{
		CSRF:               "csrf-1",
		Error:              "Fuel metrics are temporarily unavailable.",
		Vehicles:           props.Vehicles[:1],
		SummaryUnavailable: true,
	}).Render(context.Background(), &degradedBuf)
	if err != nil {
		t.Fatalf("render degraded dashboard: %v", err)
	}
	degradedHTML := degradedBuf.String()
	if !strings.Contains(degradedHTML, "Metrics unavailable") || strings.Contains(degradedHTML, "No fill-ups yet") {
		t.Errorf("degraded dashboard rendered misleading empty state: %s", degradedHTML)
	}
}
