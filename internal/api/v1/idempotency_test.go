package v1

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"gitlab.com/fueltracker/fueltracker/internal/api/gen"
	"gitlab.com/fueltracker/fueltracker/internal/auth"
	"gitlab.com/fueltracker/fueltracker/internal/security"
)

func TestIdempotencyMiddleware_replays_original_response_for_same_principal_and_payload(t *testing.T) {
	// Given
	store := newAPIFakeIdempotencyStore()
	clock := apiTestClock{at: time.Unix(100, 0).UTC()}
	service := security.NewIdempotencyService(store, clock)
	handler := idempotencyMiddleware(&service)(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Location", "/api/v1/vehicles/veh_12345678")
		writer.WriteHeader(http.StatusCreated)
		if _, err := writer.Write([]byte(`{"id":"veh_12345678"}`)); err != nil {
			t.Errorf("write response: %v", err)
		}
	}))
	body := `{"name":"truck"}`

	// When
	first := apiRequest(body, "create-vehicle")
	firstResponse := httptest.NewRecorder()
	handler.ServeHTTP(firstResponse, first)
	second := apiRequest(body, "create-vehicle")
	secondResponse := httptest.NewRecorder()
	handler.ServeHTTP(secondResponse, second)

	// Then
	require.Equal(t, http.StatusCreated, firstResponse.Code)
	require.Equal(t, firstResponse.Code, secondResponse.Code)
	require.Equal(t, firstResponse.Header(), secondResponse.Header())
	require.Equal(t, firstResponse.Body.String(), secondResponse.Body.String())
}

func TestIdempotencyMiddleware_rejects_changed_payload_and_parallel_reuse(t *testing.T) {
	// Given
	store := newAPIFakeIdempotencyStore()
	service := security.NewIdempotencyService(store, apiTestClock{at: time.Unix(100, 0).UTC()})
	handler := idempotencyMiddleware(&service)(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.WriteHeader(http.StatusCreated)
	}))
	first := apiRequest(`{"name":"truck"}`, "create-vehicle")
	firstResponse := httptest.NewRecorder()
	handler.ServeHTTP(firstResponse, first)

	// When
	changed := apiRequest(`{"name":"car"}`, "create-vehicle")
	changedResponse := httptest.NewRecorder()
	handler.ServeHTTP(changedResponse, changed)

	// Then
	require.Equal(t, http.StatusUnprocessableEntity, changedResponse.Code)

	store.seedInFlight()
	parallel := apiRequest(`{"name":"truck"}`, "create-vehicle-2")
	parallelResponse := httptest.NewRecorder()
	handler.ServeHTTP(parallelResponse, parallel)
	require.Equal(t, http.StatusConflict, parallelResponse.Code)
}

func TestIdempotencyMiddleware_does_not_replay_between_principals(t *testing.T) {
	// Given
	store := newAPIFakeIdempotencyStore()
	service := security.NewIdempotencyService(store, apiTestClock{at: time.Unix(100, 0).UTC()})
	calls := 0
	handler := idempotencyMiddleware(&service)(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		calls++
		writer.WriteHeader(http.StatusCreated)
	}))

	// When
	first := httptest.NewRecorder()
	handler.ServeHTTP(first, apiRequestForPrincipal(`{"name":"truck"}`, "shared-key", "user-1"))
	second := httptest.NewRecorder()
	handler.ServeHTTP(second, apiRequestForPrincipal(`{"name":"truck"}`, "shared-key", "user-2"))

	// Then
	require.Equal(t, http.StatusCreated, first.Code)
	require.Equal(t, http.StatusCreated, second.Code)
	require.Equal(t, 2, calls)
}

func TestGeneratedResponses_includeResourceAndCSVHeaders(t *testing.T) {
	// Given
	vehicle := gen.CreateVehicle201JSONResponse{VehicleJSONResponse: gen.VehicleJSONResponse{
		Body: gen.Vehicle{Id: "veh_12345678"}, Headers: gen.VehicleResponseHeaders{ETag: `"1"`, Location: "/api/v1/vehicles/veh_12345678"},
	}}
	csv := gen.ExportFuelEntriesCSV200TextcsvResponse{Body: io.NopCloser(strings.NewReader("")), Headers: gen.ExportFuelEntriesCSV200ResponseHeaders{ContentDisposition: `attachment; filename="fuel.csv"`}}

	// When
	vehicleResponse := httptest.NewRecorder()
	require.NoError(t, vehicle.VisitCreateVehicleResponse(vehicleResponse))
	csvResponse := httptest.NewRecorder()
	require.NoError(t, csv.VisitExportFuelEntriesCSVResponse(csvResponse))

	// Then
	require.Equal(t, "/api/v1/vehicles/veh_12345678", vehicleResponse.Header().Get("Location"))
	require.Equal(t, `"1"`, vehicleResponse.Header().Get("ETag"))
	require.Equal(t, `attachment; filename="fuel.csv"`, csvResponse.Header().Get("Content-Disposition"))
}

func apiRequest(body, key string) *http.Request {
	return apiRequestForPrincipal(body, key, "user-1")
}

func apiRequestForPrincipal(body, key, principal string) *http.Request {
	request := httptest.NewRequest(http.MethodPost, "/api/v1/vehicles", strings.NewReader(body))
	request.Header.Set("Idempotency-Key", key)
	return request.WithContext(context.WithValue(request.Context(), principalKey{}, auth.Principal{UserID: auth.UserID(principal)}))
}

type apiTestClock struct{ at time.Time }

func (clock apiTestClock) Now() time.Time { return clock.at }

type apiFakeIdempotencyStore struct {
	entries  map[string]security.IdempotencyEntry
	inFlight bool
	mu       sync.Mutex
}

func newAPIFakeIdempotencyStore() *apiFakeIdempotencyStore {
	return &apiFakeIdempotencyStore{entries: make(map[string]security.IdempotencyEntry)}
}

func (store *apiFakeIdempotencyStore) seedInFlight() {
	store.inFlight = true
}

func (store *apiFakeIdempotencyStore) ClaimIdempotency(_ context.Context, principal, operation, key string, fingerprint [32]byte, expiry time.Time) (security.IdempotencyEntry, bool, error) {
	store.mu.Lock()
	defer store.mu.Unlock()
	compound := principal + ":" + operation + ":" + key
	if store.inFlight {
		return security.IdempotencyEntry{Fingerprint: fingerprint, Complete: false}, false, nil
	}
	entry, found := store.entries[compound]
	if found {
		return entry, false, nil
	}
	store.entries[compound] = security.IdempotencyEntry{Fingerprint: fingerprint, ExpiresAt: expiry}
	return security.IdempotencyEntry{}, true, nil
}

func (store *apiFakeIdempotencyStore) CompleteIdempotency(_ context.Context, principal, operation, key string, response security.IdempotencyResponse) error {
	store.mu.Lock()
	defer store.mu.Unlock()
	store.entries[principal+":"+operation+":"+key] = security.IdempotencyEntry{Complete: true, Fingerprint: store.entries[principal+":"+operation+":"+key].Fingerprint, Response: response}
	return nil
}

func (*apiFakeIdempotencyStore) DeleteExpiredIdempotency(context.Context, time.Time) error {
	return nil
}
