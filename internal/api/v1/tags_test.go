package v1

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	contractapi "gitlab.com/fueltracker/fueltracker/api"
	"gitlab.com/fueltracker/fueltracker/internal/api/gen"
	"gitlab.com/fueltracker/fueltracker/internal/fuelentry"
	"gitlab.com/fueltracker/fueltracker/internal/security"
	"gitlab.com/fueltracker/fueltracker/internal/security/securitytest"
	"gitlab.com/fueltracker/fueltracker/internal/store"
	"gitlab.com/fueltracker/fueltracker/internal/vehicle"
)

func setupTagAPITest(t *testing.T) (*httptest.Server, uuid.UUID, string, string) {
	t.Helper()
	ownerID := uuid.New()
	otherID := uuid.New()
	vehicleID := uuid.New()
	now := time.Date(2026, 8, 24, 12, 0, 0, 0, time.UTC)

	repo := newAPITagRepo(ownerID, vehicleID)
	entrySvc := fuelentry.NewService(repo, func() time.Time { return now })
	vehicleSvc := &apiFakeVehicleService{vehicles: map[uuid.UUID]vehicle.Vehicle{
		vehicleID: {
			ID: vehicleID, OwnerID: ownerID, Nickname: "Commuter",
			Mode: vehicle.TrackingModeOdometer, DistanceUnit: vehicle.DistanceUnitKM,
			VolumeUnit: vehicle.VolumeUnitL, Currency: vehicle.CurrencyUSD,
			CreatedAt: now, UpdatedAt: now, Version: 1,
		},
	}}

	contract, err := contractapi.Contract()
	if err != nil {
		t.Fatal(err)
	}
	patStore := securitytest.NewPATStore()
	patService := security.NewPATService(patStore, e2eClock{now: now})
	ownerToken := issueTestPAT(t, &patService, ownerID.String())
	otherToken := issueTestPAT(t, &patService, otherID.String())

	apiServer := NewServer(Dependencies{
		Vehicles: vehicleSvc, Entries: entrySvc, PAT: &patService, Now: func() time.Time { return now },
	})
	handler, err := Handler(apiServer, Options{PAT: &patService, Document: contract})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(handler)
	t.Cleanup(ts.Close)
	return ts, vehicleID, ownerToken, otherToken
}

func TestMountedAPI_fuelEntryTags_validation(t *testing.T) {
	ts, vehicleID, ownerToken, _ := setupTagAPITest(t)

	for _, invalidBody := range []string{
		`{"occurred_on":"2026-08-23","distance":"12450","quantity":"10.00","unit":"liter","total":"15.00","currency":"USD","tags":["   "]}`,
		`{"occurred_on":"2026-08-23","distance":"12450","quantity":"10.00","unit":"liter","total":"15.00","currency":"USD","tags":["bad|pipe"]}`,
		`{"occurred_on":"2026-08-23","distance":"12450","quantity":"10.00","unit":"liter","total":"15.00","currency":"USD","tags":["bad,comma"]}`,
		`{"occurred_on":"2026-08-23","quantity":"10.00","unit":"liter","total":"15.00","currency":"USD","tags":["highway"]}`,
	} {
		status, _, _ := doAPI(t, ts, http.MethodPost, "/api/v1/vehicles/"+vehicleID.String()+"/fuel-entries", ownerToken, map[string]string{
			"Idempotency-Key": uuid.NewString(),
		}, invalidBody)
		if status != http.StatusUnprocessableEntity {
			t.Fatalf("invalid tags body %s -> status %d, want 422", invalidBody, status)
		}
	}
}

func TestMountedAPI_fuelEntryTags_create_filter_and_ownership(t *testing.T) {
	ts, vehicleID, ownerToken, otherToken := setupTagAPITest(t)
	created, etag := createTaggedEntry(t, ts, vehicleID, ownerToken)
	if len(created.Tags) != 2 || created.Tags[0] != "Highway" || created.Tags[1] != "work" {
		t.Fatalf("created tags = %#v", created.Tags)
	}

	assertStatus(t, ts, http.MethodGet, "/api/v1/fuel-entries/"+created.Id, otherToken, nil, "", http.StatusNotFound)
	assertStatus(t, ts, http.MethodPatch, "/api/v1/fuel-entries/"+created.Id, otherToken, map[string]string{
		"If-Match": etag,
	}, `{"tags":["stolen"]}`, http.StatusNotFound)

	listStatus, _, listBody := doAPI(t, ts, http.MethodGet, "/api/v1/vehicles/"+vehicleID.String()+"/fuel-entries?tag=highway", ownerToken, nil, "")
	if listStatus != http.StatusOK {
		t.Fatalf("list by tag status = %d, want 200", listStatus)
	}
	page := decodeJSON[gen.FuelEntryPage](t, listBody)
	if len(page.Items) != 1 || page.Items[0].Id != created.Id {
		t.Fatalf("filtered items = %#v", page.Items)
	}
}

func TestMountedAPI_fuelEntryTags_patch_and_clear(t *testing.T) {
	ts, vehicleID, ownerToken, _ := setupTagAPITest(t)
	created, etag := createTaggedEntry(t, ts, vehicleID, ownerToken)

	patchStatus, patchHeaders, patchBody := doAPI(t, ts, http.MethodPatch, "/api/v1/fuel-entries/"+created.Id, ownerToken, map[string]string{
		"If-Match": etag,
	}, `{"tags":["road trip"]}`)
	if patchStatus != http.StatusOK {
		t.Fatalf("patch tags status = %d, want 200", patchStatus)
	}
	updated := decodeJSON[gen.FuelEntry](t, patchBody)
	if len(updated.Tags) != 1 || updated.Tags[0] != "road trip" || updated.Quantity != "12.50" || updated.Unit != gen.GallonUs {
		t.Fatalf("patched entry = %#v", updated)
	}

	clearStatus, _, clearBody := doAPI(t, ts, http.MethodPatch, "/api/v1/fuel-entries/"+created.Id, ownerToken, map[string]string{
		"If-Match": patchHeaders.Get("ETag"),
	}, `{"tags":[]}`)
	if clearStatus != http.StatusOK {
		t.Fatalf("clear tags status = %d, want 200", clearStatus)
	}
	cleared := decodeJSON[gen.FuelEntry](t, clearBody)
	if cleared.Tags == nil || len(cleared.Tags) != 0 {
		t.Fatalf("cleared tags = %#v, want non-nil empty slice", cleared.Tags)
	}
}

func createTaggedEntry(t *testing.T, ts *httptest.Server, vehicleID uuid.UUID, token string) (gen.FuelEntry, string) {
	t.Helper()
	status, headers, body := doAPI(t, ts, http.MethodPost, "/api/v1/vehicles/"+vehicleID.String()+"/fuel-entries", token, map[string]string{
		"Idempotency-Key": "create-tagged-" + uuid.NewString(),
	}, `{"occurred_on":"2026-08-23","distance":"12450","quantity":"12.50","unit":"gallon_us","total":"42.50","currency":"USD","tags":["Highway","work","highway"]}`)
	if status != http.StatusCreated {
		t.Fatalf("create status = %d, want 201 (%s)", status, body)
	}
	return decodeJSON[gen.FuelEntry](t, body), headers.Get("ETag")
}

func assertStatus(t *testing.T, ts *httptest.Server, method, path, token string, headers map[string]string, body string, want int) {
	t.Helper()
	got, _, respBody := doAPI(t, ts, method, path, token, headers, body)
	if got != want {
		t.Fatalf("%s %s status = %d, want %d (%s)", method, path, got, want, respBody)
	}
}

func decodeJSON[T any](t *testing.T, raw []byte) T {
	t.Helper()
	var value T
	if err := json.Unmarshal(raw, &value); err != nil {
		t.Fatalf("decode JSON %s: %v", raw, err)
	}
	return value
}

func issueTestPAT(t *testing.T, svc *security.PATService, principal string) string {
	t.Helper()
	issued, err := svc.Issue(context.Background(), security.PATIssue{
		Principal: principal, Name: "test", Scopes: []security.Scope{
			security.ScopeVehiclesRead, security.ScopeVehiclesWrite,
			security.ScopeFuelEntriesRead, security.ScopeFuelEntriesWrite,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	token, err := issued.Reveal()
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func doAPI(t *testing.T, ts *httptest.Server, method, path, token string, headers map[string]string, body string) (int, http.Header, []byte) {
	t.Helper()
	req, err := http.NewRequest(method, ts.URL+path, bytes.NewBufferString(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	payload, readErr := io.ReadAll(resp.Body)
	closeErr := resp.Body.Close()
	if readErr != nil || closeErr != nil {
		t.Fatalf("read/close response: %v / %v", readErr, closeErr)
	}
	return resp.StatusCode, resp.Header, payload
}

type apiFakeVehicleService struct {
	vehicles map[uuid.UUID]vehicle.Vehicle
}

func (f *apiFakeVehicleService) Create(context.Context, uuid.UUID, vehicle.Input) (vehicle.Vehicle, error) {
	return vehicle.Vehicle{}, store.ErrNotFound
}

func (f *apiFakeVehicleService) Get(_ context.Context, ownerID, vehicleID uuid.UUID) (vehicle.Vehicle, error) {
	v, ok := f.vehicles[vehicleID]
	if !ok || v.OwnerID != ownerID {
		return vehicle.Vehicle{}, store.ErrNotFound
	}
	return v, nil
}

func (f *apiFakeVehicleService) List(context.Context, uuid.UUID) ([]vehicle.Vehicle, error) {
	return nil, nil
}

func (f *apiFakeVehicleService) ListActive(context.Context, uuid.UUID) ([]vehicle.Vehicle, error) {
	return nil, nil
}

func (f *apiFakeVehicleService) Update(context.Context, uuid.UUID, uuid.UUID, vehicle.Input, int64) (vehicle.Vehicle, error) {
	return vehicle.Vehicle{}, store.ErrNotFound
}

func (f *apiFakeVehicleService) Retire(context.Context, uuid.UUID, uuid.UUID, int64) (vehicle.Vehicle, error) {
	return vehicle.Vehicle{}, store.ErrNotFound
}

func (f *apiFakeVehicleService) Reactivate(context.Context, uuid.UUID, uuid.UUID, int64) (vehicle.Vehicle, error) {
	return vehicle.Vehicle{}, store.ErrNotFound
}

type apiTagRepo struct {
	entries            map[uuid.UUID]store.Entry
	ownerID, vehicleID uuid.UUID
}

func newAPITagRepo(ownerID, vehicleID uuid.UUID) *apiTagRepo {
	return &apiTagRepo{entries: make(map[uuid.UUID]store.Entry), ownerID: ownerID, vehicleID: vehicleID}
}

func (r *apiTagRepo) DuplicateExists(context.Context, uuid.UUID, uuid.UUID, time.Time) (bool, error) {
	return false, nil
}

func (r *apiTagRepo) CreateEntryTransactional(_ context.Context, input store.EntryInput) (store.Entry, error) {
	entry := store.Entry{
		ID: input.ID, UserID: input.UserID, VehicleID: input.VehicleID,
		OccurredAt: input.OccurredAt, FillStatus: input.FillStatus, VehicleMode: input.VehicleMode,
		DistanceInput: input.DistanceInput, DistanceUnit: input.DistanceUnit,
		Volume: input.Volume, VolumeUnit: input.VolumeUnit,
		UnitPrice: input.UnitPrice, Currency: input.Currency,
		Notes: input.Notes, Tags: append([]string(nil), input.Tags...), RowVersion: 1,
	}
	r.entries[entry.ID] = entry
	return entry, nil
}

func (r *apiTagRepo) GetEntry(_ context.Context, ownerID, entryID uuid.UUID) (store.Entry, error) {
	entry, ok := r.entries[entryID]
	if !ok || entry.UserID != ownerID {
		return store.Entry{}, store.ErrNotFound
	}
	return entry, nil
}

func (r *apiTagRepo) ListEntriesByTag(_ context.Context, ownerID, vehicleID uuid.UUID, tag string, _ *store.Cursor, _ int32) ([]store.Entry, error) {
	result := make([]store.Entry, 0, len(r.entries))
	for _, entry := range r.entries {
		if entry.UserID != ownerID || entry.VehicleID != vehicleID {
			continue
		}
		if tag != "" {
			matched := false
			for _, item := range entry.Tags {
				if strings.EqualFold(item, tag) {
					matched = true
					break
				}
			}
			if !matched {
				continue
			}
		}
		result = append(result, entry)
	}
	return result, nil
}

func (r *apiTagRepo) UpdateEntryTransactional(_ context.Context, input store.EntryInput, version int64) (store.Entry, error) {
	current, ok := r.entries[input.ID]
	if !ok || current.UserID != input.UserID || current.RowVersion != version {
		return store.Entry{}, store.ErrNotFound
	}
	updated := store.Entry{
		ID: input.ID, UserID: input.UserID, VehicleID: input.VehicleID,
		OccurredAt: input.OccurredAt, FillStatus: input.FillStatus, VehicleMode: input.VehicleMode,
		DistanceInput: input.DistanceInput, DistanceUnit: input.DistanceUnit,
		Volume: input.Volume, VolumeUnit: input.VolumeUnit,
		UnitPrice: input.UnitPrice, Currency: input.Currency,
		Notes: input.Notes, Tags: append([]string(nil), input.Tags...), RowVersion: version + 1,
	}
	r.entries[input.ID] = updated
	return updated, nil
}

func (r *apiTagRepo) DeleteEntryTransactional(_ context.Context, ownerID, vehicleID, entryID uuid.UUID, version int64) (store.Entry, error) {
	current, ok := r.entries[entryID]
	if !ok || current.UserID != ownerID || current.VehicleID != vehicleID || current.RowVersion != version {
		return store.Entry{}, store.ErrNotFound
	}
	delete(r.entries, entryID)
	return current, nil
}

func (r *apiTagRepo) ListStatsInputs(context.Context, uuid.UUID, uuid.UUID, time.Time, time.Time) ([]store.StatsInput, error) {
	return nil, nil
}

func (r *apiTagRepo) GetVehicleEntryContext(context.Context, uuid.UUID, uuid.UUID) (store.EntryContext, error) {
	return store.EntryContext{Mode: "odometer"}, nil
}

func (r *apiTagRepo) GetEntryEpoch(context.Context, uuid.UUID, uuid.UUID) (uuid.UUID, error) {
	return uuid.Nil, nil
}

func (r *apiTagRepo) ListUserTags(context.Context, uuid.UUID) ([]store.Tag, error) { return nil, nil }

func (r *apiTagRepo) ListVehicleTags(context.Context, uuid.UUID, uuid.UUID) ([]store.Tag, error) {
	return nil, nil
}

func (r *apiTagRepo) CreateEntryRolloverTransactional(
	context.Context, store.EntryInput, string, time.Time,
) (store.Entry, error) {
	return store.Entry{}, store.ErrNotFound
}
