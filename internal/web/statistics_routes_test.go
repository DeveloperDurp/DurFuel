package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gitlab.com/fueltracker/fueltracker/internal/auth"
	"gitlab.com/fueltracker/fueltracker/internal/statistics"
	"gitlab.com/fueltracker/fueltracker/internal/store"
)

func TestStatisticsRoutes_render_accessible_vehicle_report(t *testing.T) {
	// Given an authenticated owner with a report containing a gap and two currencies.
	ownerID, vehicleID := uuid.New(), uuid.New()
	repository := &reportRepository{entries: []store.StatsInput{
		statsInputForWeb(t, "2026-01-01T12:00:00Z", "100", "10", "full", "3", "USD"),
		statsInputForWeb(t, "2026-01-10T12:00:00Z", "110", "10", "full", "4", "USD"),
		statsInputForWeb(t, "2026-01-20T12:00:00Z", "130", "10", "full", "5", "EUR"),
	}}
	routes := NewStatisticsRoutes(StatisticsConfig{Service: statistics.NewService(repository), CSRF: fixedCSRF{}})
	recorder := serveWebRequest(routes, ownerID, http.MethodGet, "/vehicles/"+vehicleID.String()+"/statistics?from=2026-01-01&until=2026-02-01", "")
	// Then each visual series has a canvas, summary, and equivalent table.
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", recorder.Code)
	}
	body := recorder.Body.String()
	for _, marker := range []string{
		"Vehicle statistics", "Interval economy", "Rolling economy", "Monthly distance, volume, and spend",
		"Fuel price", "Cost per distance", "Odometer progression", "aria-describedby", "data-chart-payload",
		"USD", "EUR", "Gap: first_baseline",
	} {
		if !strings.Contains(body, marker) {
			t.Errorf("report does not contain %q", marker)
		}
	}
}

type reportRepository struct{ entries []store.StatsInput }

func (r *reportRepository) ListStatsInputs(
	context.Context, uuid.UUID, uuid.UUID, time.Time, time.Time,
) ([]store.StatsInput, error) {
	return r.entries, nil
}

func statsInputForWeb(
	t *testing.T, occurred, distance, volume, status, price, currency string,
) store.StatsInput {
	t.Helper()
	at, err := time.Parse(time.RFC3339, occurred)
	if err != nil {
		t.Fatal(err)
	}
	return store.StatsInput{
		ID: uuid.New(), OccurredAt: at, FillStatus: status, VehicleMode: "odometer",
		DistanceInput: text(distance), DistanceUnit: text("km"), Volume: text(volume), VolumeUnit: text("l"),
		UnitPrice: text(price), Currency: text(currency), EpochID: uuid.MustParse("00000000-0000-0000-0000-000000000016"),
	}
}

func TestStatisticsRequestValidation(t *testing.T) {
	routes := NewStatisticsRoutes(StatisticsConfig{Service: statistics.NewService(&reportRepository{}), CSRF: fixedCSRF{}})
	owner, id := uuid.New(), uuid.NewString()
	path := "/vehicles/" + id + "/statistics"
	for _, test := range []struct {
		method, path string
		want         int
	}{
		{"POST", path, 405},
		{"GET", "/other/" + id + "/statistics", 404},
		{"GET", path + "-extra", 404},
		{"GET", path + "?from=2026-01-01&until=2026-01-01", 400},
		{"GET", path + "?from=2026-01-02&until=2026-01-01", 400},
		{"GET", path + "?volume=bad", 400},
		{"GET", path + "?distance=bad", 400},
		{"GET", path + "?economy=bad", 400},
	} {
		if got := serveWebRequest(routes, owner, test.method, test.path, "").Code; got != test.want {
			t.Errorf("%s %s = %d, want %d", test.method, test.path, got, test.want)
		}
	}
}

func TestStatisticsTripFromDashboard(t *testing.T) {
	end := time.Now().UTC().Truncate(24 * time.Hour)
	entries := []store.StatsInput{
		statsInputForWeb(t, end.AddDate(0, 0, -2).Format(time.RFC3339), "100", "10", "full", "2", "USD"),
		statsInputForWeb(t, end.AddDate(0, 0, -1).Format(time.RFC3339), "320", "20", "full", "2", "USD"),
	}
	for i := range entries {
		entries[i].VehicleMode = "trip"
	}
	routes := NewStatisticsRoutes(StatisticsConfig{Service: statistics.NewService(&reportRepository{entries: entries}), CSRF: fixedCSRF{}})
	path := "/vehicles/" + uuid.NewString() + "/statistics"
	ctx := auth.WithPrincipal(t.Context(), auth.Principal{UserID: auth.UserID(uuid.NewString())})
	for _, query := range []string{"", "?from=" + entries[1].OccurredAt.Format(time.DateOnly) + "&until=" + end.Format(time.DateOnly)} {
		req := httptest.NewRequestWithContext(ctx, http.MethodGet, path+query, nil)
		if query != "" {
			req.Header.Set("HX-Request", "true")
		}
		rec := httptest.NewRecorder()
		routes.ServeHTTP(rec, req)
		body := rec.Body.String()
		if rec.Code != http.StatusOK || !strings.Contains(body, ">320<") || !strings.Contains(body, ">16<") {
			t.Errorf("GET %s returned %d, want 320 km and 16 km/L", req.URL, rec.Code)
		}
	}
}
