package web

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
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

type fixedCSRF struct{}

func (fixedCSRF) Token(*http.Request) string                { return "test" }
func (fixedCSRF) Verify(_ *http.Request, token string) bool { return token == "test" }

type webEntryRepository struct {
	entries   []store.Entry
	duplicate bool
	created   bool
}

func (r *webEntryRepository) DuplicateExists(context.Context, uuid.UUID, uuid.UUID, time.Time) (bool, error) {
	return r.duplicate, nil
}

func (r *webEntryRepository) CreateEntry(_ context.Context, input store.EntryInput) (store.Entry, error) {
	r.created = true
	entry := store.Entry{ID: input.ID, UserID: input.UserID, VehicleID: input.VehicleID, OccurredAt: input.OccurredAt, FillStatus: input.FillStatus, VehicleMode: input.VehicleMode, DistanceInput: input.DistanceInput, DistanceUnit: input.DistanceUnit, Volume: input.Volume, VolumeUnit: input.VolumeUnit, UnitPrice: input.UnitPrice, Currency: input.Currency, Notes: input.Notes, RowVersion: 1}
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

func (r *webEntryRepository) ListEntries(_ context.Context, ownerID, vehicleID uuid.UUID, _ *store.Cursor, limit int32) ([]store.Entry, error) {
	entries := make([]store.Entry, 0, limit)
	for _, entry := range r.entries {
		if entry.UserID == ownerID && entry.VehicleID == vehicleID {
			entries = append(entries, entry)
		}
	}
	return entries, nil
}

func (r *webEntryRepository) UpdateEntryAndGet(context.Context, store.EntryInput, int64) (store.Entry, error) {
	return store.Entry{}, errors.New("unused")
}

func (r *webEntryRepository) DeleteEntryAndGet(_ context.Context, _ uuid.UUID, _ uuid.UUID, _ uuid.UUID, version int64) (store.Entry, error) {
	if version != 4 {
		return store.Entry{}, store.ErrNotFound
	}
	return store.Entry{}, store.ErrConflict
}

func (r *webEntryRepository) ListStatsInputs(context.Context, uuid.UUID, uuid.UUID, time.Time, time.Time) ([]store.StatsInput, error) {
	return nil, nil
}

func text(value string) *string { return &value }
