// Package web contains progressive-enhancement HTML handlers.
package web

import (
	"embed"
	"errors"
	"html/template"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"gitlab.com/fueltracker/fueltracker/internal/auth"
	"gitlab.com/fueltracker/fueltracker/internal/fuelentry"
	"gitlab.com/fueltracker/fueltracker/internal/security"
	"gitlab.com/fueltracker/fueltracker/internal/store"
)

const csrfCookie = "csrf_token"

//go:embed templates/fuel-entry.html
var fuelEntryTemplates embed.FS

// CSRF protects browser form submissions. Token is also rendered into forms.
type CSRF interface {
	Token(*http.Request) string
	Verify(*http.Request, string) bool
}

// FuelEntryConfig supplies the route's application seam.
type FuelEntryConfig struct {
	Service *fuelentry.Service
	CSRF    CSRF
}

// FuelEntryRoutes serves owner-scoped fuel history and mutations.
type FuelEntryRoutes struct {
	service *fuelentry.Service
	csrf    CSRF
	tmpl    *template.Template
}

// NewFuelEntryRoutes constructs the HTML fuel-entry boundary.
func NewFuelEntryRoutes(config FuelEntryConfig) http.Handler {
	tmpl := template.Must(template.New("fuel-entry.html").Funcs(template.FuncMap{
		"value": func(value *string) string {
			if value == nil {
				return ""
			}
			return *value
		},
		"dateValue": func(value time.Time) string { return value.Format("2006-01-02T15:04") },
		"etag":      security.ETag,
	}).ParseFS(fuelEntryTemplates, "templates/fuel-entry.html"))
	return &FuelEntryRoutes{service: config.Service, csrf: config.CSRF, tmpl: tmpl}
}

func (routes *FuelEntryRoutes) ServeHTTP(writer http.ResponseWriter, request *http.Request) {
	ownerID, err := ownerID(request)
	if err != nil {
		http.Error(writer, "authentication required", http.StatusUnauthorized)
		return
	}
	path, ok := parseFuelEntryPath(request.URL.Path)
	if !ok {
		http.NotFound(writer, request)
		return
	}
	routes.dispatch(writer, request, ownerID, path)
}

type fuelEntryPath struct {
	action    string
	vehicleID uuid.UUID
	entryID   uuid.UUID
}

func parseFuelEntryPath(rawPath string) (fuelEntryPath, bool) {
	parts := strings.Split(strings.Trim(rawPath, "/"), "/")
	if len(parts) < 3 || parts[0] != "vehicles" || parts[2] != "fuel-entries" {
		return fuelEntryPath{}, false
	}
	vehicleID, err := uuid.Parse(parts[1])
	if err != nil {
		return fuelEntryPath{}, false
	}
	path := fuelEntryPath{vehicleID: vehicleID}
	if len(parts) == 3 {
		path.action = "collection"
		return path, true
	}
	if len(parts) > 5 || parts[3] == "new" && len(parts) != 4 {
		return fuelEntryPath{}, false
	}
	if parts[3] == "new" {
		path.action = "new"
		return path, true
	}
	entryID, err := uuid.Parse(parts[3])
	if err != nil {
		return fuelEntryPath{}, false
	}
	path.entryID = entryID
	if len(parts) == 4 {
		path.action = "detail"
		return path, true
	}
	if parts[4] != "edit" && parts[4] != "delete" {
		return fuelEntryPath{}, false
	}
	path.action = parts[4]
	return path, true
}

func (routes *FuelEntryRoutes) dispatch(
	writer http.ResponseWriter, request *http.Request, ownerID uuid.UUID, path fuelEntryPath,
) {
	switch path.action {
	case "collection":
		routes.collection(writer, request, ownerID, path.vehicleID)
	case "new":
		if request.Method == http.MethodGet {
			routes.form(writer, request, path.vehicleID, nil)
			return
		}
		http.NotFound(writer, request)
	case "detail":
		if request.Method == http.MethodGet {
			routes.detail(writer, request, ownerID, path.vehicleID, path.entryID)
			return
		}
		http.NotFound(writer, request)
	case "edit":
		routes.editAction(writer, request, ownerID, path)
	case "delete":
		routes.delete(writer, request, ownerID, path.vehicleID, path.entryID)
	}
}

func (routes *FuelEntryRoutes) editAction(
	writer http.ResponseWriter, request *http.Request, ownerID uuid.UUID, path fuelEntryPath,
) {
	switch request.Method {
	case http.MethodGet:
		routes.edit(writer, request, ownerID, path.vehicleID, path.entryID)
	case http.MethodPost:
		routes.update(writer, request, ownerID, path.vehicleID, path.entryID)
	default:
		http.NotFound(writer, request)
	}
}

func (routes *FuelEntryRoutes) collection(
	writer http.ResponseWriter, request *http.Request, ownerID, vehicleID uuid.UUID,
) {
	if request.Method != http.MethodGet {
		if request.Method == http.MethodPost {
			routes.create(writer, request, ownerID, vehicleID)
			return
		}
		http.NotFound(writer, request)
		return
	}
	var cursor *store.Cursor
	if raw := request.URL.Query().Get("cursor"); raw != "" {
		decoded, err := decodeCursor(raw)
		if err != nil {
			http.Error(writer, "invalid cursor", http.StatusBadRequest)
			return
		}
		cursor = &decoded
	}
	page, err := routes.service.List(request.Context(), ownerID, vehicleID, cursor, 25)
	if err != nil {
		http.Error(writer, "history unavailable", http.StatusInternalServerError)
		return
	}
	status, mode := request.URL.Query().Get("status"), request.URL.Query().Get("mode")
	data := pageData{
		Title: "Fuel history", Token: routes.csrf.Token(request), VehicleID: vehicleID,
		Entries: filterEntries(page.Entries, status, mode), Next: nextCursor(page.NextCursor),
		Status: status, Mode: mode,
	}
	routes.render(writer, request, "history", http.StatusOK, data)
}

func (routes *FuelEntryRoutes) form(
	writer http.ResponseWriter, request *http.Request, vehicleID uuid.UUID, entry *fuelentry.Entry,
) {
	data := pageData{
		Title: "Add fuel entry", Token: routes.csrf.Token(request), VehicleID: vehicleID,
		Entry: entry, Form: formValues{VehicleMode: "odometer", FillStatus: "full"},
	}
	routes.render(writer, request, "form", http.StatusOK, data)
}

func (routes *FuelEntryRoutes) edit(
	writer http.ResponseWriter, request *http.Request, ownerID, vehicleID, entryID uuid.UUID,
) {
	entry, err := routes.service.Get(request.Context(), ownerID, entryID)
	if err != nil || entry.VehicleID != vehicleID {
		http.NotFound(writer, request)
		return
	}
	data := pageData{
		Title: "Edit fuel entry", Token: routes.csrf.Token(request), VehicleID: vehicleID,
		Entry: entry, Form: formFromEntry(entry),
	}
	routes.render(writer, request, "form", http.StatusOK, data)
}

func (routes *FuelEntryRoutes) detail(
	writer http.ResponseWriter, request *http.Request, ownerID, vehicleID, entryID uuid.UUID,
) {
	entry, err := routes.service.Get(request.Context(), ownerID, entryID)
	if err != nil || entry.VehicleID != vehicleID {
		http.NotFound(writer, request)
		return
	}
	data := pageData{
		Title: "Fuel entry detail", Token: routes.csrf.Token(request),
		VehicleID: vehicleID, Entry: entry,
	}
	routes.render(writer, request, "detail", http.StatusOK, data)
}

func (routes *FuelEntryRoutes) create(writer http.ResponseWriter, request *http.Request, ownerID, vehicleID uuid.UUID) {
	if !routes.validCSRF(request) {
		http.Error(writer, "CSRF validation failed", http.StatusForbidden)
		return
	}
	form, input, err := parseForm(request, vehicleID)
	if err != nil {
		routes.formError(writer, request, vehicleID, form, err, http.StatusUnprocessableEntity)
		return
	}
	created, err := routes.service.Create(request.Context(), ownerID, vehicleID, input)
	if errors.Is(err, fuelentry.ErrDuplicateConfirmationRequired) {
		form.ConfirmDuplicate = true
		routes.formError(
			writer, request, vehicleID, form,
			errors.New("duplicate advisory: Confirm duplicate to continue"), http.StatusConflict,
		)
		return
	}
	if err != nil {
		routes.formError(writer, request, vehicleID, form, err, http.StatusUnprocessableEntity)
		return
	}
	routes.mutationSuccess(writer, request, vehicleID, created, "Fuel entry added")
}

func (routes *FuelEntryRoutes) update(
	writer http.ResponseWriter, request *http.Request, ownerID, vehicleID, entryID uuid.UUID,
) {
	if !routes.validCSRF(request) {
		http.Error(writer, "CSRF validation failed", http.StatusForbidden)
		return
	}
	current, err := routes.service.Get(request.Context(), ownerID, entryID)
	if err != nil || current.VehicleID != vehicleID {
		http.NotFound(writer, request)
		return
	}
	version, err := mutationVersion(request, current.RowVersion)
	if err != nil {
		http.Error(writer, "stale entry", http.StatusPreconditionFailed)
		return
	}
	form, input, err := parseForm(request, vehicleID)
	if err != nil {
		routes.formError(writer, request, vehicleID, form, err, http.StatusUnprocessableEntity)
		return
	}
	updated, err := routes.service.Update(request.Context(), ownerID, vehicleID, entryID, input, version)
	if err != nil {
		routes.formError(writer, request, vehicleID, form, err, http.StatusPreconditionFailed)
		return
	}
	routes.mutationSuccess(writer, request, vehicleID, updated, "Fuel entry updated")
}

func (routes *FuelEntryRoutes) delete(
	writer http.ResponseWriter, request *http.Request, ownerID, vehicleID, entryID uuid.UUID,
) {
	current, err := routes.service.Get(request.Context(), ownerID, entryID)
	if err != nil || current.VehicleID != vehicleID {
		http.NotFound(writer, request)
		return
	}
	if request.Method == http.MethodGet {
		data := pageData{
			Title: "Delete fuel entry", Token: routes.csrf.Token(request),
			VehicleID: vehicleID, Entry: current,
		}
		routes.render(writer, request, "delete", http.StatusOK, data)
		return
	}
	if !routes.validCSRF(request) {
		http.Error(writer, "CSRF validation failed", http.StatusForbidden)
		return
	}
	if request.FormValue("confirm_delete") != "true" {
		http.Error(writer, "explicit deletion confirmation required", http.StatusBadRequest)
		return
	}
	version, err := mutationVersion(request, current.RowVersion)
	if err != nil {
		http.Error(writer, "stale entry", http.StatusPreconditionFailed)
		return
	}
	impact, err := routes.service.Delete(request.Context(), ownerID, vehicleID, entryID, version)
	if err != nil {
		http.Error(writer, "entry changed; reload before deleting", http.StatusPreconditionFailed)
		return
	}
	data := pageData{
		Title: "Fuel history updated", Token: routes.csrf.Token(request),
		VehicleID: vehicleID, Impact: impact, Flash: "Fuel entry deleted",
	}
	routes.render(writer, request, "impact", http.StatusOK, data)
}

func (routes *FuelEntryRoutes) mutationSuccess(
	writer http.ResponseWriter, request *http.Request, vehicleID uuid.UUID, entry *fuelentry.Entry, flash string,
) {
	if isHX(request) {
		data := pageData{VehicleID: vehicleID, Entry: entry, Flash: flash, Impact: &entry.Impact}
		routes.render(writer, request, "oob", http.StatusOK, data)
		return
	}
	http.Redirect(writer, request, "/vehicles/"+vehicleID.String()+"/fuel-entries", http.StatusSeeOther)
}

func (routes *FuelEntryRoutes) formError(
	writer http.ResponseWriter, request *http.Request, vehicleID uuid.UUID, form formValues, err error, status int,
) {
	data := pageData{
		Title: "Add fuel entry", Token: routes.csrf.Token(request),
		VehicleID: vehicleID, Form: form, Error: err.Error(),
	}
	routes.render(writer, request, "form", status, data)
}

func (routes *FuelEntryRoutes) render(
	writer http.ResponseWriter, request *http.Request, name string, status int, data pageData,
) {
	writer.Header().Set("Content-Type", "text/html; charset=utf-8")
	writer.WriteHeader(status)
	if isHX(request) && name != "oob" {
		name = "fragment-" + name
	}
	if err := routes.tmpl.ExecuteTemplate(writer, name, data); err != nil {
		return
	}
}

func (routes *FuelEntryRoutes) validCSRF(request *http.Request) bool {
	return routes.csrf != nil && routes.csrf.Verify(request, request.FormValue("csrf_token"))
}

func ownerID(request *http.Request) (uuid.UUID, error) {
	principal, err := auth.PrincipalFromContext(request.Context())
	if err != nil {
		return uuid.Nil, err
	}
	return uuid.Parse(string(principal.UserID))
}

func decodeCursor(raw string) (store.Cursor, error) {
	return store.DecodeCursor(raw)
}

func nextCursor(cursor *store.Cursor) string {
	if cursor == nil {
		return ""
	}
	return store.EncodeCursor(*cursor)
}

func mutationVersion(request *http.Request, fallback int64) (int64, error) {
	if raw := request.Header.Get("If-Match"); raw != "" {
		return security.ParseIfMatch(request)
	}
	if raw := request.FormValue("version"); raw != "" {
		return strconv.ParseInt(raw, 10, 64)
	}
	return fallback, nil
}

func isHX(request *http.Request) bool { return request.Header.Get("HX-Request") == "true" }

func filterEntries(entries []fuelentry.Entry, status, mode string) []fuelentry.Entry {
	filtered := make([]fuelentry.Entry, 0, len(entries))
	for _, entry := range entries {
		if status != "" && entry.FillStatus != status {
			continue
		}
		if mode != "" && entry.VehicleMode != mode {
			continue
		}
		filtered = append(filtered, entry)
	}
	return filtered
}

var _ http.Handler = (*FuelEntryRoutes)(nil)
