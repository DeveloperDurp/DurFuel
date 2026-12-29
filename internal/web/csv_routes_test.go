package web

import (
	"bytes"
	"context"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"gitlab.com/fueltracker/fueltracker/internal/auth"
	"gitlab.com/fueltracker/fueltracker/internal/exporter"
	"gitlab.com/fueltracker/fueltracker/internal/importer"
	"gitlab.com/fueltracker/fueltracker/internal/store"
)

func TestCSVRoutes_preview_is_review_only_and_supports_HTMX(t *testing.T) {
	owner, vehicleID, batchID := uuid.New(), uuid.New(), uuid.New()
	expires := time.Date(2026, 8, 23, 13, 0, 0, 0, time.UTC)
	preview := importer.Preview{Batch: store.ImportBatch{ID: batchID, Filename: "records.csv", ExpiresAt: &expires, RowVersion: 4}, RowCount: 2}
	imports := &csvImporterFake{preview: preview}
	routes := NewCSVRoutes(CSVConfig{Importer: imports, Vehicles: csvVehicleFake{id: vehicleID, owner: owner}, CSRF: fixedCSRF{}})
	record, contentType := multipartBody(t, "records.csv", "schema_version,vehicle_id\n1,vehicle\n")
	request := httptest.NewRequest(http.MethodPost, "/vehicles/"+vehicleID.String()+"/data", record)
	request.Header.Set("Content-Type", contentType)
	request.Header.Set("HX-Request", "true")
	request = request.WithContext(auth.WithPrincipal(request.Context(), auth.Principal{UserID: auth.UserID(owner.String())}))
	recorder := httptest.NewRecorder()

	routes.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), "No entries have been committed") || !strings.Contains(recorder.Body.String(), "hx-target") {
		t.Fatalf("preview response = %d %s", recorder.Code, recorder.Body.String())
	}
	if imports.confirmed || imports.cancelled {
		t.Fatal("preview changed the staged batch")
	}
}

func TestCSVRoutes_confirm_cancel_and_error_download_are_owner_scoped(t *testing.T) {
	owner, other, batchID := uuid.New(), uuid.New(), uuid.New()
	imports := &csvImporterFake{preview: importer.Preview{Batch: store.ImportBatch{ID: batchID, RowVersion: 3}}, owner: owner}
	routes := NewCSVRoutes(CSVConfig{Importer: imports, Vehicles: csvVehicleFake{}, CSRF: fixedCSRF{}})

	request := formRequest(http.MethodPost, "/imports/"+batchID.String()+"/confirm", "version=3&csrf_token=test", other)
	recorder := httptest.NewRecorder()
	routes.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusConflict || imports.confirmed {
		t.Fatalf("other-owner confirm = %d, confirmed=%v", recorder.Code, imports.confirmed)
	}

	for _, test := range []struct {
		method, path string
		want         int
	}{
		{"POST", "cancel", 409},
		{"GET", "errors.csv", 404},
		{"GET", "cancel", 405},
		{"POST", "errors.csv", 405},
		{"POST", "confirm/extra", 404},
		{"POST", "unknown", 404},
		{"POST", "cancel/", 404},
	} {
		rec := serveWebRequest(routes, other, test.method, "/imports/"+batchID.String()+"/"+test.path, "csrf_token=test")
		if rec.Code != test.want || imports.cancelled || imports.confirmed || rec.Header().Get("Content-Disposition") != "" {
			t.Fatalf("%+v returned %d, %v", test, rec.Code, rec.Header())
		}
	}
	request = formRequest(http.MethodPost, "/imports/"+batchID.String()+"/cancel", "csrf_token=test", owner)
	recorder = httptest.NewRecorder()
	routes.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusSeeOther || !imports.cancelled {
		t.Fatalf("cancel = %d, cancelled=%v", recorder.Code, imports.cancelled)
	}

	request = httptest.NewRequest(http.MethodGet, "/imports/"+batchID.String()+"/errors.csv", nil)
	request = request.WithContext(auth.WithPrincipal(request.Context(), auth.Principal{UserID: auth.UserID(owner.String())}))
	recorder = httptest.NewRecorder()
	routes.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK || !strings.Contains(recorder.Header().Get("Content-Disposition"), "errors.csv") || recorder.Body.String() != "row,status,message\n2,rejected,invalid value\n" {
		t.Fatalf("error download = %d %s", recorder.Code, recorder.Body.String())
	}
}

func TestCSVRoutes_export_streams_safe_download_headers(t *testing.T) {
	owner, vehicleID := uuid.New(), uuid.New()
	fake := &csvExporterFake{}
	routes := NewCSVRoutes(CSVConfig{Exporter: fake, Vehicles: csvVehicleFake{id: vehicleID, owner: owner}, CSRF: fixedCSRF{}})
	path := "/vehicles/" + vehicleID.String() + "/export"
	rec := serveWebRequest(routes, owner, "GET", path+"?from=2026-01-01&until=2026-08-23", "")
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "text/csv; charset=utf-8" || !strings.Contains(rec.Header().Get("Content-Disposition"), "attachment") || rec.Body.String() != "header\n" {
		t.Fatalf("export = %d %v", rec.Code, rec.Header())
	}
	if fake.owner != owner || fake.vehicle != vehicleID || fake.dates.From.Format(time.DateOnly) != "2026-01-01" || fake.dates.Until.Format(time.DateOnly) != "2026-08-24" {
		t.Fatalf("wrong export arguments %+v", fake)
	}
	if bad := serveWebRequest(routes, owner, "GET", path+"?until=invalid", ""); bad.Code != 400 {
		t.Fatalf("invalid until = %d", bad.Code)
	}
	fake.err = errors.New("private")
	failed := serveWebRequest(routes, owner, "GET", path, "")
	if failed.Code != 500 || failed.Header().Get("Content-Disposition") != "" || strings.Contains(failed.Body.String(), "private") {
		t.Fatal("export error returned as a download or leaked details")
	}
}

func TestCSVExportAbortsAfterPartialResponse(t *testing.T) {
	owner, vehicleID := uuid.New(), uuid.New()
	routes := NewCSVRoutes(CSVConfig{
		Exporter: &csvExporterFake{afterWrite: errors.New("interrupted")},
		Vehicles: csvVehicleFake{id: vehicleID, owner: owner},
	})
	require.PanicsWithValue(t, http.ErrAbortHandler, func() {
		serveWebRequest(routes, owner, "GET", "/vehicles/"+vehicleID.String()+"/export", "")
	})
}

func TestCSVUploadBoundaries(t *testing.T) {
	owner, id := uuid.New(), uuid.New()
	expires := time.Now().Add(time.Hour)
	fake := &csvImporterFake{preview: importer.Preview{Batch: store.ImportBatch{ID: uuid.New(), ExpiresAt: &expires}}}
	routes := NewCSVRoutes(CSVConfig{Importer: fake, Vehicles: csvVehicleFake{id: id, owner: owner}, CSRF: fixedCSRF{}})
	for _, test := range []struct {
		token, header string
		size          int
		want          int
	}{
		{"test", "", -1, 400},
		{"test", "", -2, 400},
		{"bad", "", 5, 403},
		{"", "test", 5, 200},
		{"test", "", int(csvMaxUpload), 200},
		{"test", "", int(csvMaxUpload) + 1, 413},
		{"test", "", int(CSVMaxBodyBytes), 413},
	} {
		var body bytes.Buffer
		m := multipart.NewWriter(&body)
		if test.size >= 0 {
			file, err := m.CreateFormFile("file", "records.csv")
			if err != nil {
				t.Fatal(err)
			}
			if _, err = file.Write(make([]byte, test.size)); err != nil {
				t.Fatal(err)
			}
		}
		if err := m.WriteField("csrf_token", test.token); err != nil {
			t.Fatal(err)
		}
		if err := m.Close(); err != nil {
			t.Fatal(err)
		}
		if test.size == -2 {
			body.Truncate(8)
		}
		req := httptest.NewRequest("POST", "/vehicles/"+id.String()+"/data", &body)
		req.Header.Set("Content-Type", m.FormDataContentType())
		req.Header.Set("X-CSRF-Token", test.header)
		req.Header.Set("HX-Request", "true")
		req = req.WithContext(auth.WithPrincipal(req.Context(), auth.Principal{UserID: auth.UserID(owner.String())}))
		rec := httptest.NewRecorder()
		fake.previewed = false
		routes.ServeHTTP(rec, req)
		if rec.Code != test.want || fake.previewed != (test.want == 200) || fake.cancelled {
			t.Errorf("%+v = %d, previewed %t", test, rec.Code, fake.previewed)
		}
	}
}

type csvImporterFake struct {
	preview                         importer.Preview
	owner                           uuid.UUID
	confirmed, cancelled, previewed bool
}

func (fake *csvImporterFake) Preview(context.Context, uuid.UUID, string, io.Reader) (importer.Preview, error) {
	fake.previewed = true
	return fake.preview, nil
}

func (fake *csvImporterFake) Confirm(_ context.Context, owner, _ uuid.UUID, _ int64) (importer.CommitResult, error) {
	if fake.owner != uuid.Nil && owner != fake.owner {
		return importer.CommitResult{}, store.ErrNotFound
	}
	fake.confirmed = true
	return importer.CommitResult{Rows: 2}, nil
}

func (fake *csvImporterFake) Cancel(_ context.Context, owner, _ uuid.UUID) error {
	if owner != fake.owner {
		return store.ErrNotFound
	}
	fake.cancelled = true
	return nil
}

func (fake *csvImporterFake) StreamRows(_ context.Context, owner, _ uuid.UUID, sink importer.RowSink) error {
	if owner != fake.owner {
		return store.ErrNotFound
	}
	if err := sink(importer.Row{Number: 1, Status: "accepted"}); err != nil {
		return err
	}
	return sink(importer.Row{Number: 2, Status: "rejected", Error: "invalid value"})
}

type csvExporterFake struct {
	err, afterWrite error
	dates           exporter.DateRange
	owner, vehicle  uuid.UUID
}

func (fake *csvExporterFake) Stream(_ context.Context, owner, vehicle uuid.UUID, dates exporter.DateRange, out io.Writer) error {
	fake.owner, fake.vehicle, fake.dates = owner, vehicle, dates
	if fake.err != nil {
		return fake.err
	}
	if _, err := io.WriteString(out, "header\n"); err != nil {
		return err
	}
	return fake.afterWrite
}

type csvVehicleFake struct{ id, owner uuid.UUID }

func (fake csvVehicleFake) GetVehicle(_ context.Context, owner, id uuid.UUID) (store.Vehicle, error) {
	if id != fake.id || owner != fake.owner {
		return store.Vehicle{}, store.ErrNotFound
	}
	return store.Vehicle{ID: id, UserID: owner, Name: "Daily car"}, nil
}

func multipartBody(t *testing.T, filename, content string) (*bytes.Buffer, string) {
	t.Helper()
	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	if err := writer.WriteField("csrf_token", "test"); err != nil {
		t.Fatal(err)
	}
	part, err := writer.CreateFormFile("file", filename)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = io.WriteString(part, content); err != nil {
		t.Fatal(err)
	}
	if err = writer.Close(); err != nil {
		t.Fatal(err)
	}
	return body, writer.FormDataContentType()
}

func formRequest(method, path, body string, owner uuid.UUID) *http.Request {
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return request.WithContext(auth.WithPrincipal(request.Context(), auth.Principal{UserID: auth.UserID(owner.String())}))
}
