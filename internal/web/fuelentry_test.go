package web

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"gitlab.com/fueltracker/fueltracker/internal/auth"
	"gitlab.com/fueltracker/fueltracker/internal/fuelentry"
	"gitlab.com/fueltracker/fueltracker/internal/store"
)

func TestFuelEntryRoutes_render_owner_scoped_history_with_progressive_enhancement(t *testing.T) {
	// Given
	ownerID, vehicleID := uuid.New(), uuid.New()
	repository := &webEntryRepository{entries: []store.Entry{{
		ID: uuid.New(), UserID: ownerID, VehicleID: vehicleID, OccurredAt: time.Date(2026, 8, 20, 9, 0, 0, 0, time.UTC),
		FillStatus: "full", VehicleMode: "odometer", DistanceInput: text("12000"), DistanceUnit: text("km"), Volume: text("40"), VolumeUnit: text("l"), RowVersion: 3,
	}}}
	routes := NewFuelEntryRoutes(FuelEntryConfig{Service: fuelentry.NewService(repository, time.Now), CSRF: fixedCSRF{}})
	request := httptest.NewRequest(http.MethodGet, "/vehicles/"+vehicleID.String()+"/fuel-entries?status=full", nil)
	request = request.WithContext(auth.WithPrincipal(request.Context(), auth.Principal{UserID: auth.UserID(ownerID.String())}))
	recorder := httptest.NewRecorder()

	// When
	routes.ServeHTTP(recorder, request)

	// Then
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", recorder.Code)
	}
	body := recorder.Body.String()
	for _, marker := range []string{"Fuel history", "status=full", "hx-sync", "x-data", "name=\"fill_status\"", "Economy is unavailable"} {
		if !strings.Contains(body, marker) {
			t.Errorf("response does not contain %q", marker)
		}
	}
}

func TestFuelEntryRoutes_require_duplicate_confirmation_and_preserve_form_values(t *testing.T) {
	// Given
	ownerID, vehicleID := uuid.New(), uuid.New()
	repository := &webEntryRepository{duplicate: true}
	routes := NewFuelEntryRoutes(FuelEntryConfig{Service: fuelentry.NewService(repository, time.Now), CSRF: fixedCSRF{}})
	form := "occurred_at=2026-08-20T09%3A00&distance=12000&distance_unit=km&volume=40&volume_unit=l&fill_status=full&vehicle_mode=odometer&csrf_token=test"
	request := httptest.NewRequest(http.MethodPost, "/vehicles/"+vehicleID.String()+"/fuel-entries", strings.NewReader(form))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.Header.Set("HX-Request", "true")
	request = request.WithContext(auth.WithPrincipal(request.Context(), auth.Principal{UserID: auth.UserID(ownerID.String())}))
	recorder := httptest.NewRecorder()

	// When
	routes.ServeHTTP(recorder, request)

	// Then
	if recorder.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409", recorder.Code)
	}
	if !strings.Contains(recorder.Body.String(), "Confirm duplicate") || !strings.Contains(recorder.Body.String(), "value=\"40\"") {
		t.Fatalf("duplicate response did not preserve warning and input: %s", recorder.Body.String())
	}
	if repository.created {
		t.Fatal("duplicate advisory committed an entry")
	}
}

func TestFuelEntryRoutes_reject_csrf_and_stale_mutations(t *testing.T) {
	// Given
	ownerID, vehicleID, entryID := uuid.New(), uuid.New(), uuid.New()
	repository := &webEntryRepository{entries: []store.Entry{{ID: entryID, UserID: ownerID, VehicleID: vehicleID, RowVersion: 4, FillStatus: "full", VehicleMode: "odometer"}}}
	routes := NewFuelEntryRoutes(FuelEntryConfig{Service: fuelentry.NewService(repository, time.Now), CSRF: fixedCSRF{}})
	request := httptest.NewRequest(http.MethodPost, "/vehicles/"+vehicleID.String()+"/fuel-entries/"+entryID.String()+"/delete", strings.NewReader("version=3"))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request = request.WithContext(auth.WithPrincipal(request.Context(), auth.Principal{UserID: auth.UserID(ownerID.String())}))
	recorder := httptest.NewRecorder()

	// When
	routes.ServeHTTP(recorder, request)

	// Then
	if recorder.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403 for CSRF failure", recorder.Code)
	}

	request = httptest.NewRequest(http.MethodPost, "/vehicles/"+vehicleID.String()+"/fuel-entries/"+entryID.String()+"/delete", strings.NewReader("version=3&csrf_token=test&confirm_delete=true"))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.Header.Set("If-Match", `"3"`)
	request = request.WithContext(auth.WithPrincipal(request.Context(), auth.Principal{UserID: auth.UserID(ownerID.String())}))
	recorder = httptest.NewRecorder()

	// When
	routes.ServeHTTP(recorder, request)

	// Then
	if recorder.Code != http.StatusPreconditionFailed {
		t.Fatalf("status = %d, want 412 for stale delete", recorder.Code)
	}
}

func TestFuelEntryRoutes_stale_edit_preserves_submitted_version_and_validates_filters(t *testing.T) {
	ownerID, vehicleID, entryID := uuid.New(), uuid.New(), uuid.New()
	repository := &webEntryRepository{entries: []store.Entry{{
		ID: entryID, UserID: ownerID, VehicleID: vehicleID, RowVersion: 9,
		OccurredAt: time.Date(2026, 8, 20, 9, 0, 0, 0, time.UTC),
		FillStatus: "full", VehicleMode: "odometer",
		DistanceInput: text("12000"), DistanceUnit: text("km"), Volume: text("40"), VolumeUnit: text("l"),
	}}}
	routes := NewFuelEntryRoutes(FuelEntryConfig{Service: fuelentry.NewService(repository, time.Now), CSRF: fixedCSRF{}})

	form := "occurred_at=2026-08-20T09%3A00&distance=12100&distance_unit=km&volume=40&volume_unit=l&fill_status=full&vehicle_mode=odometer&version=4&csrf_token=test"
	req := httptest.NewRequest(http.MethodPost, "/vehicles/"+vehicleID.String()+"/fuel-entries/"+entryID.String()+"/edit", strings.NewReader(form))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req = req.WithContext(auth.WithPrincipal(req.Context(), auth.Principal{UserID: auth.UserID(ownerID.String())}))
	rec := httptest.NewRecorder()
	routes.ServeHTTP(rec, req)
	if rec.Code != http.StatusPreconditionFailed {
		t.Fatalf("stale edit status = %d, want 412", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `name="version" value="4"`) || !strings.Contains(rec.Body.String(), "changed in another session") {
		t.Fatalf("stale edit did not return conflict with submitted version: %s", rec.Body.String())
	}

	// Clearing volume on current version must return 422 validation error, not 412 conflict.
	invalidForm := "occurred_at=2026-08-20T09%3A00&distance=12100&distance_unit=km&volume=&volume_unit=l&fill_status=full&vehicle_mode=odometer&version=9&csrf_token=test"
	invalidReq := httptest.NewRequest(http.MethodPost, "/vehicles/"+vehicleID.String()+"/fuel-entries/"+entryID.String()+"/edit", strings.NewReader(invalidForm))
	invalidReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	invalidReq = invalidReq.WithContext(auth.WithPrincipal(invalidReq.Context(), auth.Principal{UserID: auth.UserID(ownerID.String())}))
	invalidRec := httptest.NewRecorder()
	routes.ServeHTTP(invalidRec, invalidReq)
	if invalidRec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("validation edit status = %d, want 422", invalidRec.Code)
	}
	if strings.Contains(invalidRec.Body.String(), "changed in another session") || !strings.Contains(invalidRec.Body.String(), "volume must be positive") {
		t.Fatalf("validation edit returned wrong error: %s", invalidRec.Body.String())
	}
	if !strings.Contains(invalidRec.Body.String(), `name="version" value="9"`) {
		t.Fatalf("validation edit did not preserve version 9")
	}

	// Price without currency must return 422 validation error, not reach persistence.
	pairForm := "occurred_at=2026-08-20T09%3A00&distance=12100&distance_unit=km&volume=40&volume_unit=l&unit_price=3.50&currency=&fill_status=full&vehicle_mode=odometer&version=9&csrf_token=test"
	pairReq := httptest.NewRequest(http.MethodPost, "/vehicles/"+vehicleID.String()+"/fuel-entries/"+entryID.String()+"/edit", strings.NewReader(pairForm))
	pairReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	pairReq = pairReq.WithContext(auth.WithPrincipal(pairReq.Context(), auth.Principal{UserID: auth.UserID(ownerID.String())}))
	pairRec := httptest.NewRecorder()
	routes.ServeHTTP(pairRec, pairReq)
	if pairRec.Code != http.StatusUnprocessableEntity || !strings.Contains(pairRec.Body.String(), "unit price and currency must both be provided") {
		t.Fatalf("unpaired price/currency edit = %d %s", pairRec.Code, pairRec.Body.String())
	}

	// Unexpected DB errors must return 500 with a generic message, never leaking SQLSTATE or constraint names.
	repository.updateErr = errors.New(`ERROR: new row violates check constraint "fuel_entries_price_currency_pair_ck" (SQLSTATE 23514)`)
	dbErrForm := "occurred_at=2026-08-20T09%3A00&distance=12100&distance_unit=km&volume=40&volume_unit=l&fill_status=full&vehicle_mode=odometer&version=9&csrf_token=test"
	dbErrReq := httptest.NewRequest(http.MethodPost, "/vehicles/"+vehicleID.String()+"/fuel-entries/"+entryID.String()+"/edit", strings.NewReader(dbErrForm))
	dbErrReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	dbErrReq = dbErrReq.WithContext(auth.WithPrincipal(dbErrReq.Context(), auth.Principal{UserID: auth.UserID(ownerID.String())}))
	dbErrRec := httptest.NewRecorder()
	routes.ServeHTTP(dbErrRec, dbErrReq)
	repository.updateErr = nil
	if dbErrRec.Code != http.StatusInternalServerError {
		t.Fatalf("unexpected db error status = %d, want 500", dbErrRec.Code)
	}
	if strings.Contains(dbErrRec.Body.String(), "SQLSTATE") || strings.Contains(dbErrRec.Body.String(), "fuel_entries_price_currency_pair_ck") {
		t.Fatalf("unexpected db error leaked diagnostics: %s", dbErrRec.Body.String())
	}

	// Switching populated full entry to missed with odometer distance and omitted purchase controls succeeds.
	missedForm := "occurred_at=2026-08-20T09%3A00&distance=12100&distance_unit=km&fill_status=missed&vehicle_mode=odometer&version=9&csrf_token=test"
	missedReq := httptest.NewRequest(http.MethodPost, "/vehicles/"+vehicleID.String()+"/fuel-entries/"+entryID.String()+"/edit", strings.NewReader(missedForm))
	missedReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	missedReq = missedReq.WithContext(auth.WithPrincipal(missedReq.Context(), auth.Principal{UserID: auth.UserID(ownerID.String())}))
	missedRec := httptest.NewRecorder()
	routes.ServeHTTP(missedRec, missedReq)
	if missedRec.Code != http.StatusSeeOther {
		t.Fatalf("missed edit status = %d, want 303 (body=%s)", missedRec.Code, missedRec.Body.String())
	}
	if repository.entries[0].FillStatus != "missed" || repository.entries[0].Volume != nil || repository.entries[0].DistanceInput == nil || *repository.entries[0].DistanceInput != "12100" {
		t.Fatalf("unexpected persisted missed entry: %#v", repository.entries[0])
	}

	filterReq := httptest.NewRequest(http.MethodGet, "/vehicles/"+vehicleID.String()+"/fuel-entries?status=full%26bad=1&mode=invalid", nil)
	filterReq = filterReq.WithContext(auth.WithPrincipal(filterReq.Context(), auth.Principal{UserID: auth.UserID(ownerID.String())}))
	filterRec := httptest.NewRecorder()
	routes.ServeHTTP(filterRec, filterReq)
	if filterRec.Code != http.StatusOK || !strings.Contains(filterRec.Body.String(), `data-filter="status=&amp;mode="`) {
		t.Fatalf("invalid filter params were not normalized: %d %s", filterRec.Code, filterRec.Body.String())
	}
}

func TestFuelEntryRoutes_tags_create_and_filter(t *testing.T) {
	ownerID, vehicleID := uuid.New(), uuid.New()
	repository := &webEntryRepository{}
	routes := NewFuelEntryRoutes(FuelEntryConfig{Service: fuelentry.NewService(repository, time.Now), CSRF: fixedCSRF{}})

	invalidForm := "occurred_at=2026-08-20T09%3A00&distance=12000&distance_unit=km&volume=40&volume_unit=l&fill_status=full&vehicle_mode=odometer&tags=bad%7Cpipe&csrf_token=test"
	invalidRec := serveWebRequest(routes, ownerID, http.MethodPost, "/vehicles/"+vehicleID.String()+"/fuel-entries", invalidForm)
	if invalidRec.Code != http.StatusUnprocessableEntity || !strings.Contains(invalidRec.Body.String(), `value="bad|pipe"`) {
		t.Fatalf("invalid tag response = %d %s", invalidRec.Code, invalidRec.Body.String())
	}

	for _, item := range []struct {
		at   string
		tags string
	}{
		{at: "2026-08-20T09%3A00", tags: "highway%2C+work%2C+Highway"},
		{at: "2026-08-21T09%3A00", tags: "vacation"},
	} {
		form := "occurred_at=" + item.at + "&distance=12000&distance_unit=km&volume=40&volume_unit=l&fill_status=full&vehicle_mode=odometer&tags=" + item.tags + "&csrf_token=test"
		rec := serveWebRequest(routes, ownerID, http.MethodPost, "/vehicles/"+vehicleID.String()+"/fuel-entries", form)
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("create tagged entry status = %d, want 303", rec.Code)
		}
	}

	listRec := serveWebRequest(routes, ownerID, http.MethodGet, "/vehicles/"+vehicleID.String()+"/fuel-entries?tag=HIGHWAY", "")
	if listRec.Code != http.StatusOK {
		t.Fatalf("filtered list status = %d, want 200", listRec.Code)
	}
	body := listRec.Body.String()
	if !strings.Contains(body, `data-tag-filter="HIGHWAY"`) || !strings.Contains(body, ">highway</a>") || !strings.Contains(body, ">work</a>") || strings.Contains(body, ">vacation</a>") {
		t.Fatalf("unexpected filtered history body: %s", body)
	}
}

func TestFuelEntryRoutes_tags_detail_edit_and_clear(t *testing.T) {
	ownerID, vehicleID, entryID := uuid.New(), uuid.New(), uuid.New()
	repository := &webEntryRepository{entries: []store.Entry{{
		ID: entryID, UserID: ownerID, VehicleID: vehicleID, RowVersion: 1,
		OccurredAt: time.Date(2026, 8, 20, 9, 0, 0, 0, time.UTC),
		FillStatus: "full", VehicleMode: "odometer",
		DistanceInput: text("12000"), DistanceUnit: text("km"),
		Volume: text("40"), VolumeUnit: text("l"),
		Tags: []string{"highway", "work"},
	}}}
	routes := NewFuelEntryRoutes(FuelEntryConfig{Service: fuelentry.NewService(repository, time.Now), CSRF: fixedCSRF{}})

	detailRec := serveWebRequest(routes, ownerID, http.MethodGet, "/vehicles/"+vehicleID.String()+"/fuel-entries/"+entryID.String(), "")
	if detailRec.Code != http.StatusOK || !strings.Contains(detailRec.Body.String(), ">highway</a>") {
		t.Fatalf("detail page missing tags: %d %s", detailRec.Code, detailRec.Body.String())
	}

	editPageRec := serveWebRequest(routes, ownerID, http.MethodGet, "/vehicles/"+vehicleID.String()+"/fuel-entries/"+entryID.String()+"/edit", "")
	if editPageRec.Code != http.StatusOK || !strings.Contains(editPageRec.Body.String(), `value="highway, work"`) {
		t.Fatalf("edit page missing pre-filled tags: %d %s", editPageRec.Code, editPageRec.Body.String())
	}

	clearForm := "occurred_at=2026-08-20T09%3A00&distance=12000&distance_unit=km&volume=40&volume_unit=l&fill_status=full&vehicle_mode=odometer&tags=&version=1&csrf_token=test"
	clearRec := serveWebRequest(routes, ownerID, http.MethodPost, "/vehicles/"+vehicleID.String()+"/fuel-entries/"+entryID.String()+"/edit", clearForm)
	if clearRec.Code != http.StatusSeeOther || len(repository.entries[0].Tags) != 0 {
		t.Fatalf("clearing tags failed: status=%d tags=%#v", clearRec.Code, repository.entries[0].Tags)
	}
}

func serveWebRequest(routes http.Handler, ownerID uuid.UUID, method, target, form string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, strings.NewReader(form))
	if form != "" {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	req = req.WithContext(auth.WithPrincipal(req.Context(), auth.Principal{UserID: auth.UserID(ownerID.String())}))
	rec := httptest.NewRecorder()
	routes.ServeHTTP(rec, req)
	return rec
}

type fixedCSRF struct{}

func (fixedCSRF) Token(*http.Request) string                { return "test" }
func (fixedCSRF) Verify(_ *http.Request, token string) bool { return token == "test" }

type webEntryRepository struct {
	entries   []store.Entry
	duplicate bool
	created   bool
	updateErr error
}

func (r *webEntryRepository) DuplicateExists(context.Context, uuid.UUID, uuid.UUID, time.Time) (bool, error) {
	return r.duplicate, nil
}

func (r *webEntryRepository) CreateEntryTransactional(_ context.Context, input store.EntryInput) (store.Entry, error) {
	r.created = true
	entry := store.Entry{ID: input.ID, UserID: input.UserID, VehicleID: input.VehicleID, OccurredAt: input.OccurredAt, FillStatus: input.FillStatus, VehicleMode: input.VehicleMode, DistanceInput: input.DistanceInput, DistanceUnit: input.DistanceUnit, Volume: input.Volume, VolumeUnit: input.VolumeUnit, UnitPrice: input.UnitPrice, Currency: input.Currency, Notes: input.Notes, Tags: append([]string(nil), input.Tags...), RowVersion: 1}
	r.entries = append(r.entries, entry)
	return entry, nil
}

func (r *webEntryRepository) GetEntry(_ context.Context, ownerID, entryID uuid.UUID) (store.Entry, error) {
	for _, entry := range r.entries {
		if entry.UserID == ownerID && entry.ID == entryID {
			return entry, nil
		}
	}
	return store.Entry{}, store.ErrNotFound
}

func (r *webEntryRepository) ListEntriesByTag(_ context.Context, ownerID, vehicleID uuid.UUID, tag string, _ *store.Cursor, limit int32) ([]store.Entry, error) {
	result := make([]store.Entry, 0, len(r.entries))
	for _, entry := range r.entries {
		if entry.UserID == ownerID && entry.VehicleID == vehicleID && (tag == "" || slices.ContainsFunc(entry.Tags, func(item string) bool { return strings.EqualFold(item, tag) })) {
			result = append(result, entry)
			if len(result) == int(limit) {
				break
			}
		}
	}
	return result, nil
}

func (r *webEntryRepository) UpdateEntryTransactional(_ context.Context, input store.EntryInput, version int64) (store.Entry, error) {
	if r.updateErr != nil {
		return store.Entry{}, r.updateErr
	}
	for index, entry := range r.entries {
		if entry.ID == input.ID && entry.UserID == input.UserID && entry.VehicleID == input.VehicleID {
			if entry.RowVersion != version {
				return store.Entry{}, store.ErrNotFound
			}
			updated := store.Entry{
				ID: input.ID, UserID: input.UserID, VehicleID: input.VehicleID,
				OccurredAt: input.OccurredAt, FillStatus: input.FillStatus, VehicleMode: input.VehicleMode,
				DistanceInput: input.DistanceInput, DistanceUnit: input.DistanceUnit,
				Volume: input.Volume, VolumeUnit: input.VolumeUnit,
				UnitPrice: input.UnitPrice, Currency: input.Currency,
				Notes: input.Notes, Tags: append([]string(nil), input.Tags...), RowVersion: entry.RowVersion + 1,
			}
			r.entries[index] = updated
			return updated, nil
		}
	}
	return store.Entry{}, store.ErrNotFound
}

func (r *webEntryRepository) DeleteEntryTransactional(_ context.Context, _ uuid.UUID, _ uuid.UUID, _ uuid.UUID, version int64) (store.Entry, error) {
	if version != 4 {
		return store.Entry{}, store.ErrNotFound
	}
	return store.Entry{}, store.ErrConflict
}

func (r *webEntryRepository) ListStatsInputs(context.Context, uuid.UUID, uuid.UUID, time.Time, time.Time) ([]store.StatsInput, error) {
	return nil, nil
}

func text(value string) *string { return &value }

func (r *webEntryRepository) GetVehicleEntryContext(context.Context, uuid.UUID, uuid.UUID) (store.EntryContext, error) {
	return store.EntryContext{Mode: "odometer"}, nil
}

func (r *webEntryRepository) GetEntryEpoch(context.Context, uuid.UUID, uuid.UUID) (uuid.UUID, error) {
	return uuid.Nil, nil
}

func (r *webEntryRepository) ListUserTags(context.Context, uuid.UUID) ([]store.Tag, error) {
	return nil, nil
}

func (r *webEntryRepository) ListVehicleTags(context.Context, uuid.UUID, uuid.UUID) ([]store.Tag, error) {
	return nil, nil
}

func (r *webEntryRepository) CreateEntryRolloverTransactional(
	context.Context, store.EntryInput, string, time.Time,
) (store.Entry, error) {
	return store.Entry{}, store.ErrNotFound
}
