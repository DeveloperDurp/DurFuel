package web

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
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

// CSVMaxBodyBytes allows 64 KiB for multipart framing and form fields.
const CSVMaxBodyBytes = csvMaxUpload + 64<<10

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
		writeTemplate(request.Context(), writer)
		return
	}
	if strings.HasPrefix(request.URL.Path, "/imports/") {
		routes.importAction(writer, request)
		return
	}
	parts := strings.Split(strings.TrimPrefix(request.URL.Path, "/"), "/")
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
	if request.Method == http.MethodGet {
		routes.renderPage(writer, request, http.StatusOK, ui.CSVPageProps{
			VehicleID: vehicleID,
			Title:     "Import and export",
			CSRF:      routes.config.CSRF.Token(request),
		})
		return
	}
	if request.Method != http.MethodPost {
		http.Error(writer, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	// Keep the bounded form in memory. The production filesystem is read-only.
	request.Body = http.MaxBytesReader(writer, request.Body, CSVMaxBodyBytes)
	err := request.ParseMultipartForm(CSVMaxBodyBytes)
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) || errors.Is(err, multipart.ErrMessageTooLarge) {
		routes.csvError(writer, request, http.StatusRequestEntityTooLarge, vehicleID,
			"The CSV file is larger than 10 MiB.")
		return
	}
	if err != nil || len(request.MultipartForm.File["file"]) != 1 {
		routes.csvError(writer, request, http.StatusBadRequest, vehicleID, "Choose a CSV file to preview.")
		return
	}
	header := request.MultipartForm.File["file"][0]
	if header.Size > csvMaxUpload {
		routes.csvError(writer, request, http.StatusRequestEntityTooLarge, vehicleID,
			"The CSV file is larger than 10 MiB.")
		return
	}
	if !routes.config.CSRF.Verify(request, submittedCSRF(request)) {
		http.Error(writer, "CSRF validation failed", http.StatusForbidden)
		return
	}
	file, err := header.Open()
	if err != nil {
		http.Error(writer, "Cannot open file", http.StatusBadRequest)
		return
	}
	preview, err := routes.config.Importer.Preview(request.Context(), owner, header.Filename, file)
	if closeErr := file.Close(); closeErr != nil {
		http.Error(writer, "Cannot close file", http.StatusInternalServerError)
		return
	}
	if err != nil {
		routes.csvError(writer, request, http.StatusBadRequest, vehicleID, csvErrorMessage(err))
		return
	}
	props := ui.CSVPageProps{
		VehicleID: vehicleID,
		Preview:   &preview,
		Title:     "Review CSV import",
		CSRF:      routes.config.CSRF.Token(request),
	}
	if isHX(request) {
		renderComponent(writer, request, http.StatusOK, ui.CSVPreviewFragment(props))
		return
	}
	routes.renderPage(writer, request, http.StatusOK, props)
}

func (routes *CSVRoutes) importAction(writer http.ResponseWriter, request *http.Request) {
	parts := strings.Split(strings.TrimPrefix(request.URL.Path, "/"), "/")
	if len(parts) != 3 || (parts[2] != "confirm" && parts[2] != "cancel" && parts[2] != "errors.csv") {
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
	method := http.MethodPost
	if parts[2] == "errors.csv" {
		method = http.MethodGet
	}
	if request.Method != method {
		writer.Header().Set("Allow", method)
		http.Error(writer, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if method == http.MethodGet {
		routes.errorDownload(request.Context(), writer, owner, batchID)
		return
	}
	if !routes.config.CSRF.Verify(request, submittedCSRF(request)) {
		http.Error(writer, "CSRF validation failed", http.StatusForbidden)
		return
	}
	if parts[2] == "cancel" {
		if cancelErr := routes.config.Importer.Cancel(request.Context(), owner, batchID); cancelErr != nil {
			routes.csvError(writer, request, http.StatusConflict, uuid.Nil, "This preview is no longer available.")
			return
		}
		http.Redirect(writer, request, "/", http.StatusSeeOther)
		return
	}
	version, err := strconv.ParseInt(request.PostFormValue("version"), 10, 64)
	if err != nil {
		http.Error(writer, "stale preview", http.StatusBadRequest)
		return
	}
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
}

func submittedCSRF(request *http.Request) string {
	return cmp.Or(request.PostFormValue("csrf_token"), request.Header.Get("X-CSRF-Token"))
}

func (routes *CSVRoutes) export(writer http.ResponseWriter, request *http.Request, owner, vehicleID uuid.UUID) {
	from, until := request.URL.Query().Get("from"), request.URL.Query().Get("until")
	fromTime, fromErr := csvDate(from, time.Time{})
	untilTime, untilErr := csvDate(until, time.Date(9999, 12, 31, 23, 59, 59, 0, time.UTC))
	if fromErr != nil || untilErr != nil {
		http.Error(writer, "Use YYYY-MM-DD dates for export.", http.StatusBadRequest)
		return
	}
	if until != "" {
		untilTime = untilTime.AddDate(0, 0, 1)
	}
	if !fromTime.Before(untilTime) {
		http.Error(writer, "Invalid export range", http.StatusBadRequest)
		return
	}
	streamCSV(writer, exporter.ContentDisposition(vehicleID, from, until), func(out io.Writer) error {
		dates := exporter.DateRange{From: fromTime, Until: untilTime}
		return routes.config.Exporter.Stream(request.Context(), owner, vehicleID, dates, out)
	})
}

func (routes *CSVRoutes) renderPage(
	writer http.ResponseWriter, request *http.Request, status int, props ui.CSVPageProps,
) {
	renderComponent(writer, request, status, ui.CSVPage(props))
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
		renderComponent(writer, request, status, ui.CSVErrorFragment(props))
		return
	}
	renderComponent(writer, request, status, ui.CSVErrorPage(props))
}
