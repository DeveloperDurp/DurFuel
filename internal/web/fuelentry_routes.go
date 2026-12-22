// Package web contains progressive-enhancement HTML handlers.
package web

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/a-h/templ"
	"github.com/google/uuid"

	"gitlab.com/fueltracker/fueltracker/internal/auth"
	"gitlab.com/fueltracker/fueltracker/internal/fuelentry"
	"gitlab.com/fueltracker/fueltracker/internal/security"
	"gitlab.com/fueltracker/fueltracker/internal/store"
	"gitlab.com/fueltracker/fueltracker/internal/ui"
)

const csrfCookie = "csrf_token"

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
}

// NewFuelEntryRoutes constructs the HTML fuel-entry boundary.
func NewFuelEntryRoutes(config FuelEntryConfig) http.Handler {
	return &FuelEntryRoutes{service: config.Service, csrf: config.CSRF}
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
			routes.form(writer, request, ownerID, path.vehicleID, nil)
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
	status := normalizeFillStatus(request.URL.Query().Get("status"))
	mode := normalizeVehicleMode(request.URL.Query().Get("mode"))
	tag := normalizeTagFilter(request.URL.Query().Get("tag"))
	page, err := routes.service.ListByTag(request.Context(), ownerID, vehicleID, tag, cursor, 25)
	if err != nil {
		http.Error(writer, "history unavailable", http.StatusInternalServerError)
		return
	}
	availableTags, err := routes.service.ListVehicleTags(request.Context(), ownerID, vehicleID)
	if err != nil {
		http.Error(writer, "history unavailable", http.StatusInternalServerError)
		return
	}
	props := ui.FuelHistoryProps{
		Title:         "Fuel history",
		CSRF:          routes.csrfToken(request),
		VehicleID:     vehicleID,
		Entries:       filterEntries(page.Entries, status, mode),
		Next:          nextCursor(page.NextCursor),
		Status:        status,
		Mode:          mode,
		Tag:           tag,
		AvailableTags: availableTags,
	}
	if isHX(request) {
		routes.renderComponent(writer, request, http.StatusOK, ui.FuelHistoryView(props))
		return
	}
	routes.renderComponent(writer, request, http.StatusOK, ui.FuelHistoryPage(props))
}

func (routes *FuelEntryRoutes) form(
	writer http.ResponseWriter, request *http.Request, ownerID, vehicleID uuid.UUID, entry *fuelentry.Entry,
) {
	availableTags, err := routes.service.ListUserTags(request.Context(), ownerID)
	if err != nil {
		availableTags = nil
	}
	props := ui.FuelEntryFormProps{
		Title:         "Add fuel entry",
		CSRF:          routes.csrfToken(request),
		VehicleID:     vehicleID,
		Entry:         entry,
		Form:          ui.FuelFormValues{VehicleMode: "odometer", FillStatus: "full"},
		AvailableTags: availableTags,
	}
	if isHX(request) {
		routes.renderComponent(writer, request, http.StatusOK, ui.FuelEntryFormContent(props))
		return
	}
	routes.renderComponent(writer, request, http.StatusOK, ui.FuelEntryFormPage(props))
}

func (routes *FuelEntryRoutes) edit(
	writer http.ResponseWriter, request *http.Request, ownerID, vehicleID, entryID uuid.UUID,
) {
	entry, err := routes.service.Get(request.Context(), ownerID, entryID)
	if err != nil || entry.VehicleID != vehicleID {
		http.NotFound(writer, request)
		return
	}
	availableTags, tagErr := routes.service.ListUserTags(request.Context(), ownerID)
	if tagErr != nil {
		availableTags = nil
	}
	props := ui.FuelEntryFormProps{
		Title:         "Edit fuel entry",
		CSRF:          routes.csrfToken(request),
		VehicleID:     vehicleID,
		Entry:         entry,
		Version:       entry.RowVersion,
		Form:          formFromEntry(entry),
		AvailableTags: availableTags,
	}
	if isHX(request) {
		routes.renderComponent(writer, request, http.StatusOK, ui.FuelEntryFormContent(props))
		return
	}
	routes.renderComponent(writer, request, http.StatusOK, ui.FuelEntryFormPage(props))
}

func (routes *FuelEntryRoutes) detail(
	writer http.ResponseWriter, request *http.Request, ownerID, vehicleID, entryID uuid.UUID,
) {
	entry, err := routes.service.Get(request.Context(), ownerID, entryID)
	if err != nil || entry.VehicleID != vehicleID {
		http.NotFound(writer, request)
		return
	}
	props := ui.FuelEntryDetailProps{
		Title:     "Fuel entry detail",
		CSRF:      routes.csrfToken(request),
		VehicleID: vehicleID,
		Entry:     entry,
	}
	if isHX(request) {
		routes.renderComponent(writer, request, http.StatusOK, ui.FuelEntryDetailContent(props))
		return
	}
	routes.renderComponent(writer, request, http.StatusOK, ui.FuelEntryDetailPage(props))
}

func (routes *FuelEntryRoutes) create(writer http.ResponseWriter, request *http.Request, ownerID, vehicleID uuid.UUID) {
	if !routes.validCSRF(request) {
		http.Error(writer, "CSRF validation failed", http.StatusForbidden)
		return
	}
	form, input, err := parseForm(request, vehicleID)
	if err != nil {
		routes.formError(writer, request, vehicleID, nil, 0, form, err, http.StatusUnprocessableEntity)
		return
	}
	created, err := routes.service.Create(request.Context(), ownerID, vehicleID, input)
	if errors.Is(err, fuelentry.ErrDuplicateConfirmationRequired) {
		form.ConfirmDuplicate = true
		routes.formError(
			writer, request, vehicleID, nil, 0, form,
			errors.New("duplicate advisory: Confirm duplicate to continue"), http.StatusConflict,
		)
		return
	}
	if err != nil {
		status, safeErr := safeFuelEntryError(err, false)
		routes.formError(writer, request, vehicleID, nil, 0, form, safeErr, status)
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
		routes.formError(writer, request, vehicleID, current, version, form, err, http.StatusUnprocessableEntity)
		return
	}
	updated, err := routes.service.Update(request.Context(), ownerID, vehicleID, entryID, input, version)
	if err != nil {
		status, safeErr := safeFuelEntryError(err, true)
		routes.formError(writer, request, vehicleID, current, version, form, safeErr, status)
		return
	}
	routes.mutationSuccess(writer, request, vehicleID, updated, "Fuel entry updated")
}

func safeFuelEntryError(err error, allowConflict bool) (int, error) {
	if allowConflict && (errors.Is(err, store.ErrNotFound) || errors.Is(err, store.ErrConflict)) {
		return http.StatusPreconditionFailed, errors.New("this entry changed in another session; reload the entry before saving")
	}
	switch {
	case errors.Is(err, fuelentry.ErrZeroVolume):
		return http.StatusUnprocessableEntity, fuelentry.ErrZeroVolume
	case errors.Is(err, fuelentry.ErrMissedVolume):
		return http.StatusUnprocessableEntity, fuelentry.ErrMissedVolume
	case errors.Is(err, fuelentry.ErrChronology):
		return http.StatusUnprocessableEntity, fuelentry.ErrChronology
	case errors.Is(err, fuelentry.ErrEpochMismatch):
		return http.StatusUnprocessableEntity, fuelentry.ErrEpochMismatch
	case errors.Is(err, fuelentry.ErrPriceCurrencyPair):
		return http.StatusUnprocessableEntity, fuelentry.ErrPriceCurrencyPair
	case errors.Is(err, fuelentry.ErrInvalidTag):
		return http.StatusUnprocessableEntity, err
	case errors.Is(err, fuelentry.ErrInvalidInput):
		return http.StatusUnprocessableEntity, errors.New("check the fuel entry measurements, price, and currency and try again")
	default:
		return http.StatusInternalServerError, errors.New("unable to save the fuel entry right now; try again later")
	}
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
		props := ui.FuelEntryDetailProps{
			Title:     "Delete fuel entry",
			CSRF:      routes.csrfToken(request),
			VehicleID: vehicleID,
			Entry:     current,
		}
		if isHX(request) {
			routes.renderComponent(writer, request, http.StatusOK, ui.FuelEntryDeleteContent(props))
			return
		}
		routes.renderComponent(writer, request, http.StatusOK, ui.FuelEntryDeletePage(props))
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
	props := ui.FuelEntryImpactProps{
		Title:     "Fuel history updated",
		CSRF:      routes.csrfToken(request),
		VehicleID: vehicleID,
		Impact:    impact,
		Flash:     "Fuel entry deleted",
	}
	if isHX(request) {
		routes.renderComponent(writer, request, http.StatusOK, ui.FuelEntryImpactContent(props))
		return
	}
	routes.renderComponent(writer, request, http.StatusOK, ui.FuelEntryImpactPage(props))
}

func (routes *FuelEntryRoutes) mutationSuccess(
	writer http.ResponseWriter, request *http.Request, vehicleID uuid.UUID, entry *fuelentry.Entry, flash string,
) {
	location := "/vehicles/" + vehicleID.String() + "/fuel-entries"
	if isHX(request) {
		writer.Header().Set("HX-Redirect", location)
		props := ui.FuelEntryOOBProps{VehicleID: vehicleID, Entry: entry, Flash: flash, Impact: &entry.Impact}
		routes.renderComponent(writer, request, http.StatusOK, ui.FuelEntryOOBFragment(props))
		return
	}
	http.Redirect(writer, request, location, http.StatusSeeOther)
}

func (routes *FuelEntryRoutes) formError(
	writer http.ResponseWriter,
	request *http.Request,
	vehicleID uuid.UUID,
	entry *fuelentry.Entry,
	version int64,
	form ui.FuelFormValues,
	err error,
	status int,
) {
	title := "Add fuel entry"
	if entry != nil {
		title = "Edit fuel entry"
	}
	availableTags, tagErr := routes.service.ListUserTags(request.Context(), ownerIDFromContext(request))
	if tagErr != nil {
		availableTags = nil
	}
	props := ui.FuelEntryFormProps{
		Title:         title,
		CSRF:          routes.csrfToken(request),
		VehicleID:     vehicleID,
		Entry:         entry,
		Version:       version,
		Form:          form,
		Error:         err.Error(),
		AvailableTags: availableTags,
	}
	if isHX(request) {
		routes.renderComponent(writer, request, status, ui.FuelEntryFormContent(props))
		return
	}
	routes.renderComponent(writer, request, status, ui.FuelEntryFormPage(props))
}

func (routes *FuelEntryRoutes) renderComponent(
	writer http.ResponseWriter, request *http.Request, status int, component templ.Component,
) {
	if err := ui.Render(writer, request, status, component); err != nil {
		return
	}
}

func (routes *FuelEntryRoutes) csrfToken(request *http.Request) string {
	if routes.csrf == nil {
		return ""
	}
	return routes.csrf.Token(request)
}

func (routes *FuelEntryRoutes) validCSRF(request *http.Request) bool {
	if routes.csrf == nil {
		return false
	}
	token := request.FormValue("csrf_token")
	if token == "" {
		token = request.Header.Get("X-CSRF-Token")
	}
	return routes.csrf.Verify(request, token)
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

func normalizeFillStatus(raw string) string {
	switch raw {
	case "full", "partial", "missed":
		return raw
	default:
		return ""
	}
}

func ownerIDFromContext(request *http.Request) uuid.UUID {
	id, err := ownerID(request)
	if err != nil {
		return uuid.Nil
	}
	return id
}

func normalizeTagFilter(raw string) string {
	normalized, err := fuelentry.NormalizeTag(raw)
	if err != nil {
		return ""
	}
	return normalized
}

func normalizeVehicleMode(raw string) string {
	switch raw {
	case "odometer", "trip":
		return raw
	default:
		return ""
	}
}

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
