package v1

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"gitlab.com/fueltracker/fueltracker/api"
	"gitlab.com/fueltracker/fueltracker/internal/api/gen"
	"gitlab.com/fueltracker/fueltracker/internal/exporter"
	"gitlab.com/fueltracker/fueltracker/internal/fuelentry"
	"gitlab.com/fueltracker/fueltracker/internal/security"
	"gitlab.com/fueltracker/fueltracker/internal/security/securitytest"
	"gitlab.com/fueltracker/fueltracker/internal/statistics"
	"gitlab.com/fueltracker/fueltracker/internal/store"
	"gitlab.com/fueltracker/fueltracker/internal/vehicle"
)

type vehicleRepo struct {
	profiles []store.VehicleProfile
	inputs   []store.StatsInput
	conflict bool
}

func testProfile(owner, id uuid.UUID) store.VehicleProfile {
	return store.VehicleProfile{
		UserID: owner, ID: id, Nickname: "Car", FuelType: "liquid", Currency: "EUR",
		DistanceUnit: "km", VolumeUnit: "gal_us", EconomyUnit: "distance_per_volume", Timezone: "UTC",
		Mode: "odometer", RowVersion: 1, Make: new("Original"), UpdatedAt: time.Unix(100, 0).UTC(),
	}
}

func (r *vehicleRepo) CreateVehicleProfile(_ context.Context, profile store.VehicleProfile, _ store.CalculationEpoch) (store.VehicleProfile, error) {
	profile.RowVersion = 1
	r.profiles = append(r.profiles, profile)
	return profile, nil
}

func (r *vehicleRepo) GetVehicleProfile(_ context.Context, owner, id uuid.UUID) (store.VehicleProfile, error) {
	for _, item := range r.profiles {
		if item.UserID == owner && item.ID == id {
			return item, nil
		}
	}
	return store.VehicleProfile{}, store.ErrNotFound
}

func (r *vehicleRepo) ListVehicleProfiles(_ context.Context, owner uuid.UUID, active bool) ([]store.VehicleProfile, error) {
	items := make([]store.VehicleProfile, 0, len(r.profiles))
	for _, item := range r.profiles {
		if item.UserID == owner && (!active || item.ArchivedAt == nil) {
			items = append(items, item)
		}
	}
	return items, nil
}

func (r *vehicleRepo) UpdateVehicleProfile(_ context.Context, profile store.VehicleProfile, version int64, _ *store.CalculationEpoch) (store.VehicleProfile, error) {
	if r.conflict || version != r.profiles[0].RowVersion {
		return store.VehicleProfile{}, store.ErrConflict
	}
	profile.RowVersion = version + 1
	r.profiles[0] = profile
	return profile, nil
}

func (r *vehicleRepo) ListStatsInputs(context.Context, uuid.UUID, uuid.UUID, time.Time, time.Time) ([]store.StatsInput, error) {
	return r.inputs, nil
}

func vehicleAPI(t *testing.T, owner uuid.UUID, repo *vehicleRepo, options Options) (*httptest.Server, string) {
	t.Helper()
	document, err := api.Contract()
	require.NoError(t, err)
	pat := security.NewPATService(securitytest.NewPATStore(), e2eClock{now: time.Unix(100, 0)})
	options.Document, options.PAT = document, &pat
	handler, err := Handler(NewServer(Dependencies{
		Vehicles: vehicle.NewService(repo, time.Now), Statistics: statistics.NewService(repo), Exporter: exporter.New(nil), Now: time.Now,
	}), options)
	require.NoError(t, err)
	ts := httptest.NewServer(handler)
	t.Cleanup(ts.Close)
	return ts, issueTestPAT(t, &pat, owner.String())
}

func TestVehicleUnitRoundTrip(t *testing.T) {
	owner := uuid.New()
	repo := &vehicleRepo{}
	ts, token := vehicleAPI(t, owner, repo, Options{})
	for unit, stored := range map[string]string{"liter": "l", "gallon_us": "gal_us"} {
		status, headers, body := doAPI(t, ts, http.MethodPost, "/api/v1/vehicles", token,
			map[string]string{"Idempotency-Key": unit}, `{"name":"Car","currency":"EUR","fuel_unit":"`+unit+`"}`)
		require.Equal(t, http.StatusCreated, status)
		item := decodeJSON[gen.Vehicle](t, body)
		require.Equal(t, gen.FuelUnit(unit), item.FuelUnit)
		require.Equal(t, stored, repo.profiles[len(repo.profiles)-1].VolumeUnit)
		require.Equal(t, `"1"`, headers.Get("ETag"))
		require.Equal(t, "/api/v1/vehicles/"+item.Id, headers.Get("Location"))
	}
}

func TestVehiclePatchIsAtomicAndConditional(t *testing.T) {
	owner, id := uuid.New(), uuid.New()
	repo := &vehicleRepo{profiles: []store.VehicleProfile{testProfile(owner, id)}}
	ts, token := vehicleAPI(t, owner, repo, Options{})
	path := "/api/v1/vehicles/" + id.String()
	match := map[string]string{"If-Match": `"1"`}
	status, headers, body := doAPI(t, ts, http.MethodPatch, path, token, match, `{"name":"New","status":"archived"}`)
	require.Equal(t, http.StatusOK, status)
	require.Equal(t, `"2"`, headers.Get("ETag"))
	item := decodeJSON[gen.Vehicle](t, body)
	require.Equal(t, "New", item.Name)
	require.Equal(t, gen.Archived, item.Status)
	require.Equal(t, "Original", *repo.profiles[0].Make)
	assertStatus(t, ts, http.MethodPatch, path, token, match, `{"name":"Stale"}`, http.StatusPreconditionFailed)
	match["If-Match"] = headers.Get("ETag")
	assertStatus(t, ts, http.MethodPatch, path, token, match, `{"name":" ","status":"active"}`, http.StatusUnprocessableEntity)
	require.NotNil(t, repo.profiles[0].ArchivedAt)
	repo.conflict = true
	assertStatus(t, ts, http.MethodPatch, path, token, match, `{"status":"active"}`, http.StatusPreconditionFailed)
	assertStatus(t, ts, http.MethodPatch, "/api/v1/vehicles/"+uuid.NewString(), token, match, `{"name":"Other"}`, http.StatusNotFound)
}

func TestVehiclePagination(t *testing.T) {
	owner := uuid.New()
	first := testProfile(owner, uuid.UUID{2})
	second := testProfile(owner, uuid.UUID{1})
	ts, token := vehicleAPI(t, owner, &vehicleRepo{profiles: []store.VehicleProfile{first, second}}, Options{})
	path := "/api/v1/vehicles?limit=1"
	status, _, body := doAPI(t, ts, http.MethodGet, path, token, nil, "")
	require.Equal(t, http.StatusOK, status)
	page := decodeJSON[gen.VehiclePage](t, body)
	require.Len(t, page.Items, 1)
	require.Equal(t, first.ID.String(), page.Items[0].Id)
	require.NotNil(t, page.Page.NextCursor)
	status, _, body = doAPI(t, ts, http.MethodGet, path+"&cursor="+*page.Page.NextCursor, token, nil, "")
	require.Equal(t, http.StatusOK, status)
	page = decodeJSON[gen.VehiclePage](t, body)
	require.Len(t, page.Items, 1)
	require.Equal(t, second.ID.String(), page.Items[0].Id)
	require.Nil(t, page.Page.NextCursor)
}

func TestInvalidCursors(t *testing.T) {
	ts, id, token, _ := setupTagAPITest(t)
	for _, path := range []string{"/api/v1/vehicles", "/api/v1/vehicles/" + id.String() + "/fuel-entries"} {
		t.Run(path, func(t *testing.T) {
			status, _, body := doAPI(t, ts, http.MethodGet, path+"?cursor=invalid", token, nil, "")
			require.Equal(t, http.StatusBadRequest, status)
			require.Equal(t, status, decodeJSON[Problem](t, body).Status)
		})
	}
}

func TestUnsupportedEntryStatus(t *testing.T) {
	ts, id, token, _ := setupTagAPITest(t)
	entry, etag := createTaggedEntry(t, ts, id, token)
	assertStatus(t, ts, http.MethodPatch, "/api/v1/fuel-entries/"+entry.Id, token, map[string]string{"If-Match": etag}, `{"status":"voided"}`, http.StatusUnprocessableEntity)
}

func TestUpdateEntryRequiresBody(t *testing.T) {
	ctx := apiRequestForPrincipal("", "key", uuid.NewString()).Context()
	server := NewServer(Dependencies{Entries: fuelentry.NewService(&apiTagRepo{}, time.Now)})
	_, err := server.UpdateFuelEntry(ctx, gen.UpdateFuelEntryRequestObject{Params: gen.UpdateFuelEntryParams{IfMatch: `"1"`}})
	require.Error(t, err)
}

func TestStatisticsUsesVehicleCurrencyAndVolume(t *testing.T) {
	owner := uuid.New()
	repo := &vehicleRepo{profiles: []store.VehicleProfile{testProfile(owner, uuid.New())}}
	ts, token := vehicleAPI(t, owner, repo, Options{})
	get := func() gen.Statistics {
		status, _, body := doAPI(t, ts, http.MethodGet, "/api/v1/statistics?from=2026-01-01&to=2026-01-31", token, nil, "")
		require.Equal(t, http.StatusOK, status)
		return decodeJSON[gen.Statistics](t, body)
	}
	require.Equal(t, gen.Statistics{Currency: gen.EUR, Unit: gen.GallonUs, TotalSpend: "0", TotalVolume: "0"}, get())
	for i, fill := range []struct{ distance, volume, currency string }{
		{"100", "1", "EUR"}, // Establish the initial odometer reading.
		{"200", "1", "EUR"},
		{"300", "19", "USD"},
	} {
		repo.inputs = append(repo.inputs, store.StatsInput{
			ID: uuid.New(), OccurredAt: time.Date(2026, time.January, i+1, 12, 0, 0, 0, time.UTC),
			DistanceInput: new(fill.distance), DistanceUnit: new("km"), VehicleMode: "odometer",
			Volume: new(fill.volume), VolumeUnit: new("l"), FillStatus: "full",
			UnitPrice: new("5"), Currency: new(fill.currency),
		})
	}
	stats := get()
	require.Equal(t, "5", stats.TotalSpend)
	require.Equal(t, "5.2834", stats.TotalVolume)
}

func TestStatisticsRejectsUnsupportedVehicleCurrency(t *testing.T) {
	owner := uuid.New()
	profile := testProfile(owner, uuid.New())
	profile.Currency = "CHF"
	ts, token := vehicleAPI(t, owner, &vehicleRepo{profiles: []store.VehicleProfile{profile}}, Options{})
	status, headers, body := doAPI(t, ts, http.MethodGet, "/api/v1/statistics", token, nil, "")
	require.Equal(t, http.StatusBadRequest, status)
	require.Equal(t, "application/problem+json", headers.Get("Content-Type"))
	require.Equal(t, status, decodeJSON[Problem](t, body).Status)
}

func TestReportsRequireOneActiveVehicle(t *testing.T) {
	owner := uuid.New()
	for _, profiles := range [][]store.VehicleProfile{nil, {testProfile(owner, uuid.New()), testProfile(owner, uuid.New())}} {
		ts, token := vehicleAPI(t, owner, &vehicleRepo{profiles: profiles}, Options{})
		for _, path := range []string{"/api/v1/statistics", "/api/v1/statistics/chart-series", "/api/v1/exports/fuel-entries.csv"} {
			assertStatus(t, ts, http.MethodGet, path, token, nil, "", http.StatusBadRequest)
		}
	}
}

func TestRateLimitPrecedesIdempotency(t *testing.T) {
	clk := e2eClock{now: time.Unix(100, 0)}
	limiter := security.NewRateLimiter(securitytest.NewRateStore(), clk, security.RateLimit{Limit: 1, Window: time.Minute})
	claims := securitytest.NewIdempotencyStore()
	service := security.NewIdempotencyService(claims, clk)
	owner := uuid.New()
	repo := &vehicleRepo{}
	ts, token := vehicleAPI(t, owner, repo, Options{RateLimiter: &limiter, Idempotency: &service})
	const body = `{"name":"Car","currency":"EUR","fuel_unit":"liter"}`
	request := security.IdempotencyRequest{Principal: owner.String(), Operation: "POST /api/v1/vehicles", Key: "one", Body: []byte(body)}
	first, err := service.Claim(t.Context(), request)
	require.NoError(t, err)
	require.NoError(t, service.Complete(t.Context(), first, security.IdempotencyResponse{Status: http.StatusCreated, Body: []byte("{}")}))
	for i, key := range []string{"one", "one", "two"} {
		status, headers, _ := doAPI(t, ts, http.MethodPost, "/api/v1/vehicles", token, map[string]string{"Idempotency-Key": key}, body)
		if i == 0 {
			require.Equal(t, http.StatusCreated, status)
		} else {
			require.Equal(t, http.StatusTooManyRequests, status)
		}
		require.Equal(t, "0", headers.Get("RateLimit-Remaining"))
	}
	request.Key = "two"
	claim, err := service.Claim(t.Context(), request)
	require.NoError(t, err)
	require.True(t, claim.Owner)
	require.Empty(t, repo.profiles)
}

type failingClaimStore struct{ security.IdempotencyStore }

func (failingClaimStore) ClaimIdempotency(
	context.Context, security.IdempotencyRequest, [32]byte, time.Time, time.Time,
) (security.IdempotencyEntry, bool, error) {
	return security.IdempotencyEntry{}, false, errors.New("secret store error")
}

func TestIdempotencyClaimFailuresStopWrites(t *testing.T) {
	store := failingClaimStore{}
	service := security.NewIdempotencyService(store, e2eClock{})

	for key, want := range map[string]int{"": 400, " invalid ": 400, "valid": 500} {
		t.Run("key="+key, func(t *testing.T) {
			response := httptest.NewRecorder()
			handler := idempotencyMiddleware(&service)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Fatal("write executed") }))
			handler.ServeHTTP(response, apiRequest("{}", key))
			require.Equal(t, want, response.Code)
			require.NotContains(t, response.Body.String(), "secret")
		})
	}
}

func TestBodyLimit(t *testing.T) {
	ts, token := vehicleAPI(t, uuid.New(), &vehicleRepo{}, Options{MaxBodyBytes: 8})
	assertStatus(t, ts, http.MethodPost, "/api/v1/vehicles", token, map[string]string{"Idempotency-Key": "valid"}, `{"name":"too big"}`, http.StatusRequestEntityTooLarge)
}

func TestPartialPanic(t *testing.T) {
	for _, timeout := range []time.Duration{0, time.Second} {
		t.Run(timeout.String(), func(t *testing.T) {
			handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "text/plain")
				w.Header().Set("Location", "/secret")
				w.WriteHeader(http.StatusCreated)
				if _, err := w.Write([]byte("partial")); err != nil {
					t.Error(err)
				}
				panic("secret")
			})
			response := httptest.NewRecorder()
			Recovery(Limits(0, timeout, handler)).ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/", nil))
			require.Equal(t, http.StatusInternalServerError, response.Code)
			require.Equal(t, "application/problem+json", response.Header().Get("Content-Type"))
			require.Empty(t, response.Header().Get("Location"))
			require.NotContains(t, response.Body.String(), "partial")
			require.NotContains(t, response.Body.String(), "secret")
			require.Equal(t, response.Code, decodeJSON[Problem](t, response.Body.Bytes()).Status)
		})
	}
}
