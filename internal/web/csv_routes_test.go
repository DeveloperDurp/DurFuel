package web

import (
	"bytes"
	"context"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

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
	routes := NewCSVRoutes(CSVConfig{Importer: imports, Exporter: csvExporterFake{}, Vehicles: csvVehicleFake{id: vehicleID, owner: owner}, CSRF: fixedCSRF{}})
	record, contentType := multipartBody(t, "records.csv", "schema_version,vehicle_id\n1,vehicle\n")
	request := httptest.NewRequest(http.MethodPost, "/vehicles/"+vehicleID.String()+"/data", record)
	request.Header.Set("Content-Type", contentType)
	request.Header.Set("HX-Request", "true")
	request = request.WithContext(auth.WithPrincipal(request.Context(), auth.Principal{UserID: auth.UserID(owner.String())}))
	request.AddCookie(&http.Cookie{Name: csrfCookie, Value: "test"})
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
	routes := NewCSVRoutes(CSVConfig{Importer: imports, Exporter: csvExporterFake{}, Vehicles: csvVehicleFake{}, CSRF: fixedCSRF{}})

	request := formRequest(http.MethodPost, "/imports/"+batchID.String()+"/confirm", "version=3&csrf_token=test", other)
	recorder := httptest.NewRecorder()
	routes.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusConflict || imports.confirmed {
		t.Fatalf("other-owner confirm = %d, confirmed=%v", recorder.Code, imports.confirmed)
	}

	request = formRequest(http.MethodPost, "/imports/"+batchID.String()+"/cancel", "version=3&csrf_token=test", owner)
	recorder = httptest.NewRecorder()
	routes.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusSeeOther || !imports.cancelled {
		t.Fatalf("cancel = %d, cancelled=%v", recorder.Code, imports.cancelled)
	}

	request = httptest.NewRequest(http.MethodGet, "/imports/"+batchID.String()+"/errors.csv", nil)
	request = request.WithContext(auth.WithPrincipal(request.Context(), auth.Principal{UserID: auth.UserID(owner.String())}))
	recorder = httptest.NewRecorder()
	routes.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK || !strings.Contains(recorder.Header().Get("Content-Disposition"), "errors.csv") || !strings.Contains(recorder.Body.String(), "message") {
		t.Fatalf("error download = %d %s", recorder.Code, recorder.Body.String())
	}
}

func TestCSVRoutes_export_streams_safe_download_headers(t *testing.T) {
	owner, vehicleID := uuid.New(), uuid.New()
	exporterFake := csvExporterFake{body: "schema_version,notes\n1,'=SUM(A1)\n"}
	routes := NewCSVRoutes(CSVConfig{Importer: &csvImporterFake{}, Exporter: exporterFake, Vehicles: csvVehicleFake{id: vehicleID, owner: owner}, CSRF: fixedCSRF{}})
	request := httptest.NewRequest(http.MethodGet, "/vehicles/"+vehicleID.String()+"/export?from=2026-01-01&until=2026-08-23", nil)
	request = request.WithContext(auth.WithPrincipal(request.Context(), auth.Principal{UserID: auth.UserID(owner.String())}))
	recorder := httptest.NewRecorder()

	routes.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK || recorder.Header().Get("Content-Type") != "text/csv; charset=utf-8" || !strings.Contains(recorder.Header().Get("Content-Disposition"), "attachment") || !strings.Contains(recorder.Body.String(), "'=SUM") {
		t.Fatalf("export = %d headers=%v body=%s", recorder.Code, recorder.Header(), recorder.Body.String())
	}
}

func TestCSVLimitReader_marks_overflow_without_buffering_the_upload(t *testing.T) {
	reader := &csvLimitReader{source: strings.NewReader("12345"), remaining: 4}
	if _, err := io.ReadAll(reader); err != nil {
		t.Fatal(err)
	}
	if !reader.exceeded {
		t.Fatal("limit reader did not mark the fifth byte as overflow")
	}
}

type csvImporterFake struct {
	preview              importer.Preview
	owner                uuid.UUID
	confirmed, cancelled bool
}

func (fake *csvImporterFake) Preview(context.Context, uuid.UUID, string, io.Reader) (importer.Preview, error) {
	return fake.preview, nil
}

func (fake *csvImporterFake) Confirm(_ context.Context, owner, _ uuid.UUID, _ int64) (importer.CommitResult, error) {
	if fake.owner != uuid.Nil && owner != fake.owner {
		return importer.CommitResult{}, store.ErrNotFound
	}
	fake.confirmed = true
	return importer.CommitResult{Rows: 2}, nil
}

func (fake *csvImporterFake) Cancel(context.Context, uuid.UUID, uuid.UUID) error {
	fake.cancelled = true
	return nil
}

func (fake *csvImporterFake) StreamRows(context.Context, uuid.UUID, uuid.UUID, importer.RowSink) error {
	return nil
}

type csvExporterFake struct{ body string }

func (fake csvExporterFake) Stream(_ context.Context, _ uuid.UUID, _ uuid.UUID, _ exporter.DateRange, destination io.Writer) error {
	_, err := io.WriteString(destination, fake.body)
	return err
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
	request.AddCookie(&http.Cookie{Name: csrfCookie, Value: "test"})
	return request.WithContext(auth.WithPrincipal(request.Context(), auth.Principal{UserID: auth.UserID(owner.String())}))
}
