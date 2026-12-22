package integration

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
	"github.com/stretchr/testify/require"

	contractapi "gitlab.com/fueltracker/fueltracker/api"
	"gitlab.com/fueltracker/fueltracker/internal/api/gen"
	v1 "gitlab.com/fueltracker/fueltracker/internal/api/v1"
	"gitlab.com/fueltracker/fueltracker/internal/csvio"
	"gitlab.com/fueltracker/fueltracker/internal/exporter"
	"gitlab.com/fueltracker/fueltracker/internal/fuelentry"
	"gitlab.com/fueltracker/fueltracker/internal/importer"
	"gitlab.com/fueltracker/fueltracker/internal/security"
	"gitlab.com/fueltracker/fueltracker/internal/store"
	"gitlab.com/fueltracker/fueltracker/internal/vehicle"
)

type fixedIntegrationPATClock struct{ now time.Time }

func (c fixedIntegrationPATClock) Now() time.Time { return c.now }

func TestTags_postgres_crud_filter_delete_safety_and_owner_isolation(t *testing.T) {
	f := newStoreFixture(t)
	ctx := context.Background()
	entrySvc := fuelentry.NewService(f.pool, fixedIntegrationClock)
	vehicleSvc := vehicle.NewService(f.pool, fixedIntegrationClock)

	ownerVehicle, err := vehicleSvc.Create(ctx, f.owner, integrationVehicleInput())
	require.NoError(t, err)
	secondVehicle, err := vehicleSvc.Create(ctx, f.owner, integrationVehicleInput())
	require.NoError(t, err)
	otherVehicle, err := vehicleSvc.Create(ctx, f.other, integrationVehicleInput())
	require.NoError(t, err)

	// Create tagged entries for owner across two vehicles and for another user with the same tag name.
	firstInput := fuelInput("2026-08-20T12:00:00Z", "100", "10", "full")
	firstInput.Tags = []string{"Highway", "commute", "highway"}
	first, err := entrySvc.Create(ctx, f.owner, ownerVehicle.ID, firstInput)
	require.NoError(t, err)
	require.Equal(t, []string{"commute", "Highway"}, first.Tags)

	secondInput := fuelInput("2026-08-21T12:00:00Z", "150", "12", "full")
	secondInput.Tags = []string{"highway", "Road Trip"}
	second, err := entrySvc.Create(ctx, f.owner, ownerVehicle.ID, secondInput)
	require.NoError(t, err)
	// Case-insensitive reuse preserves the existing tag casing ("Highway") without duplicating rows.
	require.Equal(t, []string{"Highway", "Road Trip"}, second.Tags)

	otherVehicleInput := fuelInput("2026-08-22T12:00:00Z", "200", "11", "full")
	otherVehicleInput.Tags = []string{"trailer"}
	_, err = entrySvc.Create(ctx, f.owner, secondVehicle.ID, otherVehicleInput)
	require.NoError(t, err)

	foreignInput := fuelInput("2026-08-20T12:00:00Z", "300", "9", "full")
	foreignInput.Tags = []string{"highway", "secret-other"}
	foreignEntry, err := entrySvc.Create(ctx, f.other, otherVehicle.ID, foreignInput)
	require.NoError(t, err)

	// Verify owner-scoped tag listing and vehicle-scoped tag listing.
	ownerTags, err := entrySvc.ListUserTags(ctx, f.owner)
	require.NoError(t, err)
	require.Equal(t, []string{"commute", "Highway", "Road Trip", "trailer"}, ownerTags)

	vehicleTags, err := entrySvc.ListVehicleTags(ctx, f.owner, ownerVehicle.ID)
	require.NoError(t, err)
	require.Equal(t, []string{"commute", "Highway", "Road Trip"}, vehicleTags)

	otherTags, err := entrySvc.ListUserTags(ctx, f.other)
	require.NoError(t, err)
	require.Equal(t, []string{"highway", "secret-other"}, otherTags)

	// Verify SQL-level tag filtering with cursor pagination.
	page1, err := entrySvc.ListByTag(ctx, f.owner, ownerVehicle.ID, "highway", nil, 1)
	require.NoError(t, err)
	require.Len(t, page1.Entries, 1)
	require.Equal(t, second.ID, page1.Entries[0].ID)
	require.NotNil(t, page1.NextCursor)

	page2, err := entrySvc.ListByTag(ctx, f.owner, ownerVehicle.ID, "HIGHWAY", page1.NextCursor, 10)
	require.NoError(t, err)
	require.Len(t, page2.Entries, 1)
	require.Equal(t, first.ID, page2.Entries[0].ID)

	// Cross-tenant tag attachment is rejected at the store boundary.
	ownerTagRows, err := f.pool.ListUserTags(ctx, f.owner)
	require.NoError(t, err)
	otherTagRows, err := f.pool.ListUserTags(ctx, f.other)
	require.NoError(t, err)
	require.NotEmpty(t, ownerTagRows)
	require.NotEmpty(t, otherTagRows)
	require.ErrorIs(t, f.pool.AttachEntryTag(ctx, f.owner, first.ID, otherTagRows[0].ID), store.ErrNotFound)
	require.ErrorIs(t, f.pool.AttachEntryTag(ctx, f.other, first.ID, otherTagRows[0].ID), store.ErrNotFound)
	require.ErrorIs(t, f.pool.AttachEntryTag(ctx, f.other, foreignEntry.ID, ownerTagRows[0].ID), store.ErrNotFound)

	// Editing tags replaces attached tags and removing all tags clears links.
	editInput := fuelInput("2026-08-20T12:00:00Z", "100", "10", "full")
	editInput.Tags = []string{"errands"}
	edited, err := entrySvc.Update(ctx, f.owner, ownerVehicle.ID, first.ID, editInput, first.RowVersion)
	require.NoError(t, err)
	require.Equal(t, []string{"errands"}, edited.Tags)

	// Stale version delete does NOT detach tags from a live entry.
	_, err = entrySvc.Delete(ctx, f.owner, ownerVehicle.ID, edited.ID, edited.RowVersion-1)
	require.ErrorIs(t, err, store.ErrNotFound)
	reloaded, err := entrySvc.Get(ctx, f.owner, edited.ID)
	require.NoError(t, err)
	require.Equal(t, []string{"errands"}, reloaded.Tags)

	// Valid delete detaches fuel_entry_tags atomically in the same transaction despite ON DELETE RESTRICT.
	_, err = entrySvc.Delete(ctx, f.owner, ownerVehicle.ID, edited.ID, edited.RowVersion)
	require.NoError(t, err)
	_, err = entrySvc.Get(ctx, f.owner, edited.ID)
	require.ErrorIs(t, err, store.ErrNotFound)
	var linkCount int
	require.NoError(t, f.pool.Pool().QueryRow(ctx, "SELECT count(*) FROM fuel_entry_tags WHERE fuel_entry_id=$1", edited.ID).Scan(&linkCount))
	require.Zero(t, linkCount)
}

func TestTags_postgres_csv_import_export_round_trip(t *testing.T) {
	f := newStoreFixture(t)
	ctx := context.Background()
	now := time.Date(2026, 8, 23, 12, 0, 0, 0, time.UTC)
	vehicleSvc := vehicle.NewService(f.pool, fixedIntegrationClock)
	entrySvc := fuelentry.NewService(f.pool, fixedIntegrationClock)
	createdVehicle, err := vehicleSvc.Create(ctx, f.owner, integrationVehicleInput())
	require.NoError(t, err)

	imp, err := importer.New(f.pool, importer.Options{
		TTL: time.Hour, Clock: &fixedImportClock{now: now}, CSV: csvio.DefaultOptions(),
	})
	require.NoError(t, err)

	// Invalid 51-character tag is rejected during Preview with a tags row diagnostic and blocked at Confirm.
	badTag := strings.Repeat("a", fuelentry.MaxTagLength+1)
	badCSV := "schema_version,vehicle_id,vehicle_name,occurrence_time,local_date,offset_minutes,tracking_mode,distance,distance_unit,odometer,odometer_unit,volume,volume_unit,total_price,unit_price,currency,fill_status,fuel_type,station,city_percentage,tags,notes\n" +
		"1," + createdVehicle.ID.String() + ",Daily,2026-08-23T12:00:00Z,2026-08-23,0,odometer,,,12000,mi,40,gal_us,,1.5,USD,full,petrol,Station,," + badTag + ",Bad\n"
	badPreview, err := imp.Preview(ctx, f.owner, "bad-tags.csv", strings.NewReader(badCSV))
	require.NoError(t, err)
	require.Equal(t, 1, badPreview.Rejected)
	var diag []importer.Row
	require.NoError(t, imp.StreamRows(ctx, f.owner, badPreview.Batch.ID, func(row importer.Row) error {
		diag = append(diag, row)
		return nil
	}))
	require.Len(t, diag, 1)
	require.Contains(t, diag[0].Error, "tags")
	_, err = imp.Confirm(ctx, f.owner, badPreview.Batch.ID, badPreview.Batch.RowVersion)
	require.ErrorIs(t, err, importer.ErrInvalid)

	csvBody := "schema_version,vehicle_id,vehicle_name,occurrence_time,local_date,offset_minutes,tracking_mode,distance,distance_unit,odometer,odometer_unit,volume,volume_unit,total_price,unit_price,currency,fill_status,fuel_type,station,city_percentage,tags,notes\n" +
		"1," + createdVehicle.ID.String() + ",Daily,2026-08-23T12:00:00Z,2026-08-23,0,odometer,,,12000,mi,40,gal_us,,1.5,USD,full,petrol,Station,,\"commute|Road Trip\",First\n" +
		"1," + createdVehicle.ID.String() + ",Daily,2026-08-24T12:00:00Z,2026-08-24,0,odometer,,,12500,mi,42,gal_us,,1.6,USD,full,petrol,Station,,\"'=formula|work\",Second\n"

	preview, err := imp.Preview(ctx, f.owner, "tagged.csv", strings.NewReader(csvBody))
	require.NoError(t, err)
	require.Equal(t, 2, preview.RowCount)
	require.Zero(t, preview.Rejected)

	committed, err := imp.Confirm(ctx, f.owner, preview.Batch.ID, preview.Batch.RowVersion)
	require.NoError(t, err)
	require.Equal(t, 2, committed.Rows)

	var exported bytes.Buffer
	err = exporter.New(f.pool).Stream(ctx, f.owner, createdVehicle.ID, exporter.DateRange{
		From: now.Add(-time.Hour), Until: now.Add(48 * time.Hour),
	}, &exported)
	require.NoError(t, err)
	require.NotContains(t, exported.String(), ",=formula")

	var records []csvio.Record
	_, err = csvio.Parse(ctx, bytes.NewReader(exported.Bytes()), csvio.DefaultOptions(), func(rec csvio.Record) error {
		records = append(records, rec)
		return nil
	})
	require.NoError(t, err)
	require.Len(t, records, 2)
	require.Equal(t, []string{"commute", "Road Trip"}, textStrings(records[0].Tags))
	require.Equal(t, []string{"=formula", "work"}, textStrings(records[1].Tags))

	// Imported entries on a service-created vehicle inherit the active epoch and can have tags edited and cleared.
	page, err := entrySvc.List(ctx, f.owner, createdVehicle.ID, nil, 10)
	require.NoError(t, err)
	require.Len(t, page.Entries, 2)
	target := page.Entries[0]
	editInput := fuelInput("2026-08-24T12:00:00Z", "12500", "42", "full")
	editInput.Tags = []string{"edited-after-import"}
	updated, err := entrySvc.Update(ctx, f.owner, createdVehicle.ID, target.ID, editInput, target.RowVersion)
	require.NoError(t, err)
	require.Equal(t, []string{"edited-after-import"}, updated.Tags)

	editInput.Tags = nil
	cleared, err := entrySvc.Update(ctx, f.owner, createdVehicle.ID, target.ID, editInput, updated.RowVersion)
	require.NoError(t, err)
	require.Empty(t, cleared.Tags)
}

func TestTags_postgres_api_v1_end_to_end_and_owner_isolation(t *testing.T) {
	f := newStoreFixture(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	clk := fixedIntegrationPATClock{now: now}

	vehicleSvc := vehicle.NewService(f.pool, clk.Now)
	entrySvc := fuelentry.NewService(f.pool, clk.Now)
	patSvc := security.NewPATService(f.pool, clk)
	idempSvc := security.NewIdempotencyService(f.pool, clk)

	ownerVehicle, err := vehicleSvc.Create(ctx, f.owner, integrationVehicleInput())
	require.NoError(t, err)
	otherVehicle, err := vehicleSvc.Create(ctx, f.other, integrationVehicleInput())
	require.NoError(t, err)

	ownerPAT, err := patSvc.Issue(ctx, security.PATIssue{
		Principal: f.owner.String(), Name: "owner-api",
		Scopes: []security.Scope{
			security.ScopeVehiclesRead, security.ScopeVehiclesWrite,
			security.ScopeFuelEntriesRead, security.ScopeFuelEntriesWrite,
		},
	})
	require.NoError(t, err)
	ownerToken, err := ownerPAT.Reveal()
	require.NoError(t, err)

	otherPAT, err := patSvc.Issue(ctx, security.PATIssue{
		Principal: f.other.String(), Name: "other-api",
		Scopes: []security.Scope{
			security.ScopeVehiclesRead, security.ScopeVehiclesWrite,
			security.ScopeFuelEntriesRead, security.ScopeFuelEntriesWrite,
		},
	})
	require.NoError(t, err)
	otherToken, err := otherPAT.Reveal()
	require.NoError(t, err)

	contract, err := contractapi.Contract()
	require.NoError(t, err)
	handler, err := v1.Handler(v1.NewServer(v1.Dependencies{
		Vehicles: vehicleSvc, Entries: entrySvc, PAT: &patSvc, Now: clk.Now,
	}), v1.Options{PAT: &patSvc, Idempotency: &idempSvc, Document: contract})
	require.NoError(t, err)
	ts := httptest.NewServer(handler)
	t.Cleanup(ts.Close)

	// Omitting distance or submitting zero odometer reading returns 422 rather than fabricating readings or failing with 500.
	missingDistStatus, _, _ := apiRequest(t, ts, http.MethodPost, "/api/v1/vehicles/"+ownerVehicle.ID.String()+"/fuel-entries", ownerToken, map[string]string{
		"Idempotency-Key": "pg-tag-missing-dist",
	}, `{"occurred_on":"2026-08-23","quantity":"12.50","unit":"gallon_us","total":"3.50","currency":"USD","tags":["Highway"]}`)
	require.Equal(t, http.StatusUnprocessableEntity, missingDistStatus)

	zeroDistStatus, _, _ := apiRequest(t, ts, http.MethodPost, "/api/v1/vehicles/"+ownerVehicle.ID.String()+"/fuel-entries", ownerToken, map[string]string{
		"Idempotency-Key": "pg-tag-zero-dist",
	}, `{"occurred_on":"2026-08-23","distance":"0","quantity":"12.50","unit":"gallon_us","total":"3.50","currency":"USD","tags":["Highway"]}`)
	require.Equal(t, http.StatusUnprocessableEntity, zeroDistStatus)

	// POST creates a tagged entry in PostgreSQL with explicit odometer reading.
	createdStatus, createdHeaders, createdBody := apiRequest(t, ts, http.MethodPost, "/api/v1/vehicles/"+ownerVehicle.ID.String()+"/fuel-entries", ownerToken, map[string]string{
		"Idempotency-Key": "pg-tag-create-1",
	}, `{"occurred_on":"2026-08-23","distance":"12450","quantity":"12.50","unit":"gallon_us","total":"3.50","currency":"USD","tags":["Highway","work"]}`)
	require.Equal(t, http.StatusCreated, createdStatus, string(createdBody))
	var created gen.FuelEntry
	require.NoError(t, json.Unmarshal(createdBody, &created))
	require.Equal(t, gen.TagList{"Highway", "work"}, created.Tags)
	etag := createdHeaders.Get("ETag")
	require.NotEmpty(t, etag)

	// Duplicate date with a different Idempotency-Key returns 409 Conflict instead of silently duplicating.
	dupStatus, _, _ := apiRequest(t, ts, http.MethodPost, "/api/v1/vehicles/"+ownerVehicle.ID.String()+"/fuel-entries", ownerToken, map[string]string{
		"Idempotency-Key": "pg-tag-create-dup",
	}, `{"occurred_on":"2026-08-23","distance":"12500","quantity":"10.00","unit":"gallon_us","total":"3.50","currency":"USD","tags":["Highway"]}`)
	require.Equal(t, http.StatusConflict, dupStatus)

	// Successive monotonic odometer reading succeeds; regressing odometer returns 422.
	nextStatus, nextHeaders, nextBody := apiRequest(t, ts, http.MethodPost, "/api/v1/vehicles/"+ownerVehicle.ID.String()+"/fuel-entries", ownerToken, map[string]string{
		"Idempotency-Key": "pg-tag-create-2",
	}, `{"occurred_on":"2026-08-24","distance":"12800","quantity":"11.00","unit":"gallon_us","total":"3.60","currency":"USD","tags":["commute"]}`)
	require.Equal(t, http.StatusCreated, nextStatus, string(nextBody))
	var secondEntry gen.FuelEntry
	require.NoError(t, json.Unmarshal(nextBody, &secondEntry))

	// PATCHing the second entry to roll back its odometer below the first returns 422 and leaves history unchanged.
	secondEntryURL := "/api/v1/fuel-entries/" + secondEntry.Id
	rollbackStatus, _, _ := apiRequest(t, ts, http.MethodPatch, secondEntryURL, ownerToken, map[string]string{
		"If-Match": nextHeaders.Get("ETag"),
	}, `{"distance":"12000","tags":["rolled-back"]}`)
	require.Equal(t, http.StatusUnprocessableEntity, rollbackStatus)
	checkStatus, checkHeaders, checkBody := apiRequest(t, ts, http.MethodGet, secondEntryURL, ownerToken, nil, "")
	require.Equal(t, http.StatusOK, checkStatus)
	var unchanged gen.FuelEntry
	require.NoError(t, json.Unmarshal(checkBody, &unchanged))
	require.Equal(t, gen.TagList{"commute"}, unchanged.Tags)
	require.Equal(t, nextHeaders.Get("ETag"), checkHeaders.Get("ETag"))
	storedSecond, err := entrySvc.Get(ctx, f.owner, uuid.MustParse(secondEntry.Id))
	require.NoError(t, err)
	require.NotNil(t, storedSecond.DistanceInput)
	require.Equal(t, "12800.000000", *storedSecond.DistanceInput)
	require.NotNil(t, storedSecond.DistanceUnit)
	require.Equal(t, "mi", *storedSecond.DistanceUnit)
	require.Equal(t, int64(1), storedSecond.RowVersion)

	// PATCHing distance_unit from mi to km without raising the reading rolls back in km and returns 422.
	unitRollbackStatus, _, _ := apiRequest(t, ts, http.MethodPatch, secondEntryURL, ownerToken, map[string]string{
		"If-Match": nextHeaders.Get("ETag"),
	}, `{"distance_unit":"km","tags":["unit-rollback"]}`)
	require.Equal(t, http.StatusUnprocessableEntity, unitRollbackStatus)
	afterUnitRollback, err := entrySvc.Get(ctx, f.owner, uuid.MustParse(secondEntry.Id))
	require.NoError(t, err)
	require.Equal(t, []string{"commute"}, afterUnitRollback.Tags)
	require.NotNil(t, afterUnitRollback.DistanceInput)
	require.Equal(t, "12800.000000", *afterUnitRollback.DistanceInput)
	require.NotNil(t, afterUnitRollback.DistanceUnit)
	require.Equal(t, "mi", *afterUnitRollback.DistanceUnit)
	require.Equal(t, int64(1), afterUnitRollback.RowVersion)

	regressStatus, _, _ := apiRequest(t, ts, http.MethodPost, "/api/v1/vehicles/"+ownerVehicle.ID.String()+"/fuel-entries", ownerToken, map[string]string{
		"Idempotency-Key": "pg-tag-create-regress",
	}, `{"occurred_on":"2026-08-25","distance":"12000","quantity":"10.00","unit":"gallon_us","total":"3.50","currency":"USD","tags":["bad"]}`)
	require.Equal(t, http.StatusUnprocessableEntity, regressStatus)

	// Backdated entry with odometer consistent with prior chronology succeeds.
	backdatedStatus, _, backdatedBody := apiRequest(t, ts, http.MethodPost, "/api/v1/vehicles/"+ownerVehicle.ID.String()+"/fuel-entries", ownerToken, map[string]string{
		"Idempotency-Key": "pg-tag-create-backdated",
	}, `{"occurred_on":"2026-08-20","distance":"12100","quantity":"10.50","unit":"gallon_us","total":"3.40","currency":"USD","tags":["baseline"]}`)
	require.Equal(t, http.StatusCreated, backdatedStatus, string(backdatedBody))

	// Other user creates their own entry with the same tag name, and cannot access owner's entry.
	otherStatus, _, otherBody := apiRequest(t, ts, http.MethodPost, "/api/v1/vehicles/"+otherVehicle.ID.String()+"/fuel-entries", otherToken, map[string]string{
		"Idempotency-Key": "pg-tag-create-other",
	}, `{"occurred_on":"2026-08-23","distance":"5000","quantity":"8.00","unit":"liter","total":"1.50","currency":"USD","tags":["highway"]}`)
	require.Equal(t, http.StatusCreated, otherStatus, string(otherBody))

	foreignGetStatus, _, _ := apiRequest(t, ts, http.MethodGet, "/api/v1/fuel-entries/"+created.Id, otherToken, nil, "")
	require.Equal(t, http.StatusNotFound, foreignGetStatus)
	foreignPatchStatus, _, _ := apiRequest(t, ts, http.MethodPatch, "/api/v1/fuel-entries/"+created.Id, otherToken, map[string]string{
		"If-Match": etag,
	}, `{"tags":["hijack"]}`)
	require.Equal(t, http.StatusNotFound, foreignPatchStatus)

	// GET list filtered by ?tag= returns only owner's matching entry.
	filteredStatus, _, filteredBody := apiRequest(t, ts, http.MethodGet, "/api/v1/vehicles/"+ownerVehicle.ID.String()+"/fuel-entries?tag=highway", ownerToken, nil, "")
	require.Equal(t, http.StatusOK, filteredStatus)
	var page gen.FuelEntryPage
	require.NoError(t, json.Unmarshal(filteredBody, &page))
	require.Len(t, page.Items, 1)
	require.Equal(t, created.Id, page.Items[0].Id)

	// PATCH updates tags in PostgreSQL and stale ETag returns 412.
	patchStatus, patchHeaders, patchBody := apiRequest(t, ts, http.MethodPatch, "/api/v1/fuel-entries/"+created.Id, ownerToken, map[string]string{
		"If-Match": etag,
	}, `{"tags":["road trip"]}`)
	require.Equal(t, http.StatusOK, patchStatus, string(patchBody))
	var patched gen.FuelEntry
	require.NoError(t, json.Unmarshal(patchBody, &patched))
	require.Equal(t, gen.TagList{"road trip"}, patched.Tags)
	newETag := patchHeaders.Get("ETag")
	require.NotEqual(t, etag, newETag)

	stalePatchStatus, _, _ := apiRequest(t, ts, http.MethodPatch, "/api/v1/fuel-entries/"+created.Id, ownerToken, map[string]string{
		"If-Match": etag,
	}, `{"tags":["stale"]}`)
	require.Equal(t, http.StatusPreconditionFailed, stalePatchStatus)

	// DELETE removes the tagged entry cleanly (204).
	deleteStatus, _, _ := apiRequest(t, ts, http.MethodDelete, "/api/v1/fuel-entries/"+created.Id, ownerToken, map[string]string{
		"If-Match": newETag,
	}, "")
	require.Equal(t, http.StatusNoContent, deleteStatus)
}

func TestTags_postgres_post_rollover_tag_patch_and_epoch_chronology(t *testing.T) {
	f := newStoreFixture(t)
	ctx := context.Background()
	clk := fixedIntegrationPATClock{now: time.Now().UTC().Truncate(time.Second)}
	vehicleSvc := vehicle.NewService(f.pool, clk.Now)
	entrySvc := fuelentry.NewService(f.pool, clk.Now)
	patSvc := security.NewPATService(f.pool, clk)
	idempSvc := security.NewIdempotencyService(f.pool, clk)

	createdVehicle, err := vehicleSvc.Create(ctx, f.owner, integrationVehicleInput())
	require.NoError(t, err)

	// Given an odometer history with a 100 mi reading followed by an explicit rollover to 10 mi.
	_, err = entrySvc.Create(
		ctx, f.owner, createdVehicle.ID, fuelInput("2026-08-20T12:00:00Z", "100", "10", "full"),
	)
	require.NoError(t, err)
	rollover := fuelInput("2026-08-21T12:00:00Z", "10", "10", "full")
	rollover.Rollover = true
	replacement, err := entrySvc.Create(ctx, f.owner, createdVehicle.ID, rollover)
	require.NoError(t, err)

	ownerPAT, err := patSvc.Issue(ctx, security.PATIssue{
		Principal: f.owner.String(), Name: "rollover-api",
		Scopes: []security.Scope{security.ScopeFuelEntriesRead, security.ScopeFuelEntriesWrite},
	})
	require.NoError(t, err)
	ownerToken, err := ownerPAT.Reveal()
	require.NoError(t, err)

	contract, err := contractapi.Contract()
	require.NoError(t, err)
	handler, err := v1.Handler(v1.NewServer(v1.Dependencies{
		Vehicles: vehicleSvc, Entries: entrySvc, PAT: &patSvc, Now: clk.Now,
	}), v1.Options{PAT: &patSvc, Idempotency: &idempSvc, Document: contract})
	require.NoError(t, err)
	ts := httptest.NewServer(handler)
	t.Cleanup(ts.Close)

	// When a tag-only PATCH targets the post-rollover 10 mi baseline entry.
	baseURL := "/api/v1/fuel-entries/" + replacement.ID.String()
	getStatus, getHeaders, _ := apiRequest(t, ts, http.MethodGet, baseURL, ownerToken, nil, "")
	require.Equal(t, http.StatusOK, getStatus)
	patchStatus, _, patchBody := apiRequest(t, ts, http.MethodPatch, baseURL, ownerToken, map[string]string{
		"If-Match": getHeaders.Get("ETag"),
	}, `{"tags":["post-rollover","commute"]}`)

	// Then the PATCH succeeds without being blocked by the previous epoch's 100 mi reading.
	require.Equal(t, http.StatusOK, patchStatus, string(patchBody))
	var patched gen.FuelEntry
	require.NoError(t, json.Unmarshal(patchBody, &patched))
	require.Equal(t, gen.TagList{"commute", "post-rollover"}, patched.Tags)

	// And a subsequent entry within the new epoch enforces chronology against 10 mi (not 100 mi).
	vehicleEntriesURL := "/api/v1/vehicles/" + createdVehicle.ID.String() + "/fuel-entries"
	secondPayload := `{"occurred_on":"2026-08-22","distance":"25","quantity":"8.00",` +
		`"unit":"gallon_us","total":"3.50","currency":"USD","tags":["commute"]}`
	secondStatus, secondHeaders, secondBody := apiRequest(
		t, ts, http.MethodPost, vehicleEntriesURL, ownerToken,
		map[string]string{"Idempotency-Key": "pg-rollover-next-1"}, secondPayload,
	)
	require.Equal(t, http.StatusCreated, secondStatus, string(secondBody))
	var second gen.FuelEntry
	require.NoError(t, json.Unmarshal(secondBody, &second))

	secondURL := "/api/v1/fuel-entries/" + second.Id
	badPatchStatus, _, _ := apiRequest(t, ts, http.MethodPatch, secondURL, ownerToken, map[string]string{
		"If-Match": secondHeaders.Get("ETag"),
	}, `{"distance":"5","tags":["bad"]}`)
	require.Equal(t, http.StatusUnprocessableEntity, badPatchStatus)

	// 15 km is below the 10 mi (16.09344 km) post-rollover baseline and must return 422.
	unitBadStatus, _, _ := apiRequest(t, ts, http.MethodPatch, secondURL, ownerToken, map[string]string{
		"If-Match": secondHeaders.Get("ETag"),
	}, `{"distance":"15","distance_unit":"km","tags":["unit-bad"]}`)
	require.Equal(t, http.StatusUnprocessableEntity, unitBadStatus)
}

func apiRequest(t *testing.T, ts *httptest.Server, method, path, token string, headers map[string]string, body string) (int, http.Header, []byte) {
	t.Helper()
	req, err := http.NewRequest(method, ts.URL+path, strings.NewReader(body))
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer "+token)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := ts.Client().Do(req)
	require.NoError(t, err)
	payload, readErr := io.ReadAll(resp.Body)
	closeErr := resp.Body.Close()
	require.NoError(t, readErr)
	require.NoError(t, closeErr)
	return resp.StatusCode, resp.Header, payload
}

func textStrings(items []csvio.Text) []string {
	out := make([]string, 0, len(items))
	for _, item := range items {
		out = append(out, item.String())
	}
	return out
}
