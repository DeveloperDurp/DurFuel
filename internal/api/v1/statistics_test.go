package v1

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"gitlab.com/fueltracker/fueltracker/internal/api/gen"
	"gitlab.com/fueltracker/fueltracker/internal/security"
	"gitlab.com/fueltracker/fueltracker/internal/security/securitytest"
	"gitlab.com/fueltracker/fueltracker/internal/statistics"
	"gitlab.com/fueltracker/fueltracker/internal/store"
	"gitlab.com/fueltracker/fueltracker/internal/vehicle"
)

type reportFixture struct {
	vehicle.Repository
	volume, unit, price string
}

func (f *reportFixture) ListVehicleProfiles(_ context.Context, owner uuid.UUID, _ bool) ([]store.VehicleProfile, error) {
	return []store.VehicleProfile{{
		ID: uuid.New(), UserID: owner, Nickname: "Car", FuelType: "liquid", Mode: "odometer",
		Currency: "USD", DistanceUnit: "km", VolumeUnit: "l", EconomyUnit: "distance_per_volume", Timezone: "UTC",
	}}, nil
}

func (f *reportFixture) ListStatsInputs(_ context.Context, _, id uuid.UUID, from, _ time.Time) ([]store.StatsInput, error) {
	miles, usd := "mi", "USD"
	fill := func(day int, reading string) store.StatsInput {
		return store.StatsInput{
			ID: uuid.New(), VehicleID: id, OccurredAt: from.AddDate(0, 0, day), VehicleMode: "odometer", FillStatus: "full",
			DistanceInput: &reading, DistanceUnit: &miles, Volume: &f.volume, VolumeUnit: &f.unit,
		}
	}
	closing := fill(2, "216.7")
	if f.price != "" {
		closing.UnitPrice, closing.Currency = &f.price, &usd
	}
	return []store.StatsInput{fill(1, "100"), closing}, nil
}

func TestStatisticsRoundOnceAtAPIPrecision(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	pat := security.NewPATService(securitytest.NewPATStore(), e2eClock{now: now})
	issued, err := pat.Issue(t.Context(), security.PATIssue{
		Principal: uuid.NewString(), Name: "reports", Scopes: []security.Scope{security.ScopeStatsRead},
	})
	require.NoError(t, err)
	token, err := issued.Reveal()
	require.NoError(t, err)
	for _, tc := range []struct{ volume, unit, price, litres, spend, economy string }{
		{"10.272", "gal_us", "3.0068", "38.8837", "30.8858", "4.83"},
		{"10", "gal_us", "", "37.8541", "0", "4.9614"},
		{"3.5", "l", "1", "3.5", "3.5", "53.6601"},
		{"1.23456", "l", "1", "1.2346", "1.2346", "152.1274"},
	} {
		t.Run(tc.volume, func(t *testing.T) {
			repo := &reportFixture{volume: tc.volume, unit: tc.unit, price: tc.price}
			server := NewServer(Dependencies{
				Vehicles: vehicle.NewService(repo, time.Now), Statistics: statistics.NewService(repo),
				Now: func() time.Time { return now },
			})
			handler, handlerErr := Handler(server, Options{PAT: &pat})
			require.NoError(t, handlerErr)
			ts := httptest.NewServer(handler)
			t.Cleanup(ts.Close)
			get := func(path string) []byte {
				t.Helper()
				status, headers, body := doAPI(t, ts, http.MethodGet, path, token, nil, "")
				t.Logf("GET %s -> %d %s %s", path, status, headers.Get("Content-Type"), body)
				require.Equal(t, http.StatusOK, status)
				return body
			}
			summary := decodeJSON[gen.Statistics](t, get("/api/v1/statistics"))
			require.Equal(t, tc.litres, summary.TotalVolume)
			require.Equal(t, tc.spend, summary.TotalSpend)

			chart := decodeJSON[gen.ChartSeries](t, get("/api/v1/statistics/chart-series"))
			require.Len(t, chart.Points, 2)
			require.Equal(t, tc.economy, chart.Points[1].Value)
		})
	}
}
