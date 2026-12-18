package web

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"gitlab.com/fueltracker/fueltracker/internal/exporter"
	"gitlab.com/fueltracker/fueltracker/internal/importer"
	"gitlab.com/fueltracker/fueltracker/internal/store"
	"gitlab.com/fueltracker/fueltracker/internal/ui"
)

const csvMaxUpload int64 = 10 << 20

// CSVImporter is the owner-scoped staged import service used by the HTML routes.
type CSVImporter interface {
	Preview(context.Context, uuid.UUID, string, io.Reader) (importer.Preview, error)
	Confirm(context.Context, uuid.UUID, uuid.UUID, int64) (importer.CommitResult, error)
	Cancel(context.Context, uuid.UUID, uuid.UUID) error
	StreamRows(context.Context, uuid.UUID, uuid.UUID, importer.RowSink) error
}

// CSVExporter streams owner-scoped authoritative fuel records.
type CSVExporter interface {
	Stream(context.Context, uuid.UUID, uuid.UUID, exporter.DateRange, io.Writer) error
}

// CSVVehicleStore resolves a vehicle while enforcing ownership.
type CSVVehicleStore interface {
	GetVehicle(context.Context, uuid.UUID, uuid.UUID) (store.Vehicle, error)
}

// CSVConfig supplies the CSV route dependencies.
type CSVConfig struct {
	Importer CSVImporter
	Exporter CSVExporter
	Vehicles CSVVehicleStore
	CSRF     CSRF
}

// CSVRoutes serves the progressive-enhancement CSV workflow.
type CSVRoutes struct{ config CSVConfig }

// NewCSVRoutes constructs the owner-scoped CSV handler.
func NewCSVRoutes(config CSVConfig) http.Handler {
	return &CSVRoutes{config: config}
}

func (routes *CSVRoutes) ServeHTTP(writer http.ResponseWriter, request *http.Request) {
	if request.URL.Path == "/csv/template" && request.Method == http.MethodGet {
		writeTemplate(writer)
		return
	}
	if strings.HasPrefix(request.URL.Path, "/imports/") {
		routes.importAction(writer, request)
		return
	}
	parts := strings.Split(strings.Trim(request.URL.Path, "/"), "/")
	if len(parts) != 3 || parts[0] != "vehicles" {
		http.NotFound(writer, request)
		return
	}
	vehicleID, err := uuid.Parse(parts[1])
	if err != nil {
		http.NotFound(writer, request)
		return
	}
	owner, err := ownerID(request)
	if err != nil {
		http.Error(writer, "authentication required", http.StatusUnauthorized)
		return
	}
	if _, err = routes.config.Vehicles.GetVehicle(request.Context(), owner, vehicleID); err != nil {
		http.NotFound(writer, request)
		return
	}
	switch {
	case parts[2] == "data":
		routes.data(writer, request, owner, vehicleID)
	case parts[2] == "export" && request.Method == http.MethodGet:
		routes.export(writer, request, owner, vehicleID)
	default:
		http.NotFound(writer, request)
	}
}

func (routes *CSVRoutes) data(writer http.ResponseWriter, request *http.Request, owner, vehicleID uuid.UUID) {
	vehicle, err := routes.config.Vehicles.GetVehicle(request.Context(), owner, vehicleID)
	if err != nil {
		http.NotFound(writer, request)
		return
	}
	if request.Method == http.MethodGet {
		routes.renderPage(writer, request, http.StatusOK, ui.CSVPageProps{
			VehicleID: vehicle.ID,
			Title:     "Import and export",
			CSRF:      routes.config.CSRF.Token(request),
		})
		return
	}
	if request.Method != http.MethodPost {
		http.Error(writer, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	reader, err := request.MultipartReader()
	if err != nil {
		routes.csvError(writer, request, http.StatusBadRequest, vehicle.ID, "Choose a CSV file to preview.")
		return
	}
	part, token, err := csvFilePart(reader)
	if err != nil || !routes.config.CSRF.Verify(request, token) {
		http.Error(writer, "CSRF validation failed", http.StatusForbidden)
		return
	}
	limited := &csvLimitReader{source: part, remaining: csvMaxUpload + 1}
	preview, err := routes.config.Importer.Preview(request.Context(), owner, part.FileName(), limited)
	if limited.exceeded {
		if cancelErr := routes.config.Importer.Cancel(request.Context(), owner, preview.Batch.ID); cancelErr != nil {
			http.Error(writer, "preview cleanup failed", http.StatusInternalServerError)
			return
		}
		routes.csvError(
			writer, request, http.StatusRequestEntityTooLarge, vehicle.ID,
			"The CSV file is larger than 10 MiB.",
		)
		return
	}
	if err != nil {
		routes.csvError(writer, request, http.StatusBadRequest, vehicle.ID, csvErrorMessage(err))
		return
	}
	props := ui.CSVPageProps{
		VehicleID: vehicle.ID,
		Preview:   &preview,
		Title:     "Review CSV import",
		CSRF:      routes.config.CSRF.Token(request),
	}
	if isHX(request) {
		if renderErr := ui.Render(writer, request, http.StatusOK, ui.CSVPreviewFragment(props)); renderErr != nil {
			return
		}
		return
	}
	routes.renderPage(writer, request, http.StatusOK, props)
}

func (routes *CSVRoutes) importAction(writer http.ResponseWriter, request *http.Request) {
	parts := strings.Split(strings.Trim(request.URL.Path, "/"), "/")
	if len(parts) < 3 {
		http.NotFound(writer, request)
		return
	}
	batchID, err := uuid.Parse(parts[1])
	if err != nil {
		http.NotFound(writer, request)
		return
	}
	owner, err := ownerID(request)
	if err != nil {
		http.Error(writer, "authentication required", http.StatusUnauthorized)
		return
	}
	if parts[2] == "errors.csv" && request.Method == http.MethodGet {
		routes.errorDownload(writer, request, owner, batchID)
		return
	}
	if request.Method != http.MethodPost || !routes.config.CSRF.Verify(request, request.FormValue("csrf_token")) {
		http.Error(writer, "CSRF validation failed", http.StatusForbidden)
		return
	}
	version, err := strconv.ParseInt(request.FormValue("version"), 10, 64)
	if err != nil {
		http.Error(writer, "stale preview", http.StatusBadRequest)
		return
	}
	switch parts[2] {
	case "confirm":
		result, confirmErr := routes.config.Importer.Confirm(request.Context(), owner, batchID, version)
		if confirmErr != nil {
			routes.csvError(writer, request, http.StatusConflict, uuid.Nil, csvErrorMessage(confirmErr))
			return
		}
		routes.renderPage(writer, request, http.StatusOK, ui.CSVPageProps{
			Title:   "Import complete",
			CSRF:    routes.config.CSRF.Token(request),
			Message: fmt.Sprintf("Imported %d fuel entries.", result.Rows),
		})
	case "cancel":
		if cancelErr := routes.config.Importer.Cancel(request.Context(), owner, batchID); cancelErr != nil {
			routes.csvError(writer, request, http.StatusConflict, uuid.Nil, "This preview is no longer available.")
			return
		}
		http.Redirect(writer, request, "/", http.StatusSeeOther)
	default:
		http.NotFound(writer, request)
	}
}

func (routes *CSVRoutes) export(writer http.ResponseWriter, request *http.Request, owner, vehicleID uuid.UUID) {
	from, until := request.URL.Query().Get("from"), request.URL.Query().Get("until")
	fromTime, fromErr := csvDate(from, time.Time{})
	untilTime, untilErr := csvDate(until, time.Date(9999, 12, 31, 23, 59, 59, 0, time.UTC))
	if fromErr != nil || untilErr != nil {
		http.Error(writer, "Use YYYY-MM-DD dates for export.", http.StatusBadRequest)
		return
	}
	writer.Header().Set("Content-Type", "text/csv; charset=utf-8")
	writer.Header().Set("Content-Disposition", exporter.ContentDisposition(vehicleID, from, until))
	dateRange := exporter.DateRange{From: fromTime, Until: untilTime}
	if err := routes.config.Exporter.Stream(request.Context(), owner, vehicleID, dateRange, writer); err != nil {
		return
	}
}

func (routes *CSVRoutes) renderPage(
	writer http.ResponseWriter, request *http.Request, status int, props ui.CSVPageProps,
) {
	if err := ui.Render(writer, request, status, ui.CSVPage(props)); err != nil {
		return
	}
}

func (routes *CSVRoutes) csvError(
	writer http.ResponseWriter, request *http.Request, status int, vehicleID uuid.UUID, message string,
) {
	props := ui.CSVPageProps{
		Title:     "CSV import problem",
		CSRF:      routes.config.CSRF.Token(request),
		VehicleID: vehicleID,
		Message:   message,
	}
	if isHX(request) {
		if err := ui.Render(writer, request, status, ui.CSVErrorFragment(props)); err != nil {
			return
		}
		return
	}
	if err := ui.Render(writer, request, status, ui.CSVErrorPage(props)); err != nil {
		return
	}
}
