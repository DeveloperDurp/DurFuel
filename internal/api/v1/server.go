// Package v1 implements the authenticated generated API resource boundary.
package v1

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"gitlab.com/fueltracker/fueltracker/internal/account"
	"gitlab.com/fueltracker/fueltracker/internal/api/gen"
	"gitlab.com/fueltracker/fueltracker/internal/auth"
	"gitlab.com/fueltracker/fueltracker/internal/exporter"
	"gitlab.com/fueltracker/fueltracker/internal/fuelentry"
	"gitlab.com/fueltracker/fueltracker/internal/security"
	"gitlab.com/fueltracker/fueltracker/internal/statistics"
	"gitlab.com/fueltracker/fueltracker/internal/store"
	"gitlab.com/fueltracker/fueltracker/internal/vehicle"
)

// ErrResourceHandlerUnavailable identifies a missing API service dependency.
var ErrResourceHandlerUnavailable = errors.New("API resource handler unavailable")

// Server maps generated API requests to application services.
type Server struct {
	account    *account.Service
	vehicles   *vehicle.Service
	entries    *fuelentry.Service
	statistics *statistics.Service
	exporter   *exporter.Service
	pat        *security.PATService
	now        func() time.Time
}

// Dependencies supplies application services to Server.
type Dependencies struct {
	Account    *account.Service
	Vehicles   *vehicle.Service
	Entries    *fuelentry.Service
	Statistics *statistics.Service
	Exporter   *exporter.Service
	PAT        *security.PATService
	Now        func() time.Time
}

// NewServer constructs a generated API server from application services.
func NewServer(dependencies ...Dependencies) Server {
	server := Server{now: time.Now}
	if len(dependencies) == 0 {
		return server
	}
	server.account = dependencies[0].Account
	server.vehicles = dependencies[0].Vehicles
	server.entries = dependencies[0].Entries
	server.statistics = dependencies[0].Statistics
	server.exporter = dependencies[0].Exporter
	server.pat = dependencies[0].PAT
	if dependencies[0].Now != nil {
		server.now = dependencies[0].Now
	}
	return server
}

func (s Server) owner(ctx context.Context) (uuid.UUID, error) {
	principal, err := auth.PrincipalFromContext(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	owner, err := uuid.Parse(string(principal.UserID))
	if err != nil {
		return uuid.Nil, auth.ErrUnauthenticated
	}
	return owner, nil
}

// ExportFuelEntriesCSV streams the authenticated owner's fuel entries.
func (s Server) ExportFuelEntriesCSV(
	ctx context.Context, request gen.ExportFuelEntriesCSVRequestObject,
) (gen.ExportFuelEntriesCSVResponseObject, error) {
	owner, err := s.owner(ctx)
	if err != nil || s.exporter == nil {
		return nil, unavailable(err)
	}
	item, err := s.activeVehicle(ctx, owner)
	if err != nil {
		return nil, err
	}
	from, until := dateRange(request.Params.From, request.Params.To, s.now())
	var body bytes.Buffer
	if err = s.exporter.Stream(ctx, owner, item.ID,
		exporter.DateRange{From: from, Until: until}, &body); err != nil {
		return nil, err
	}
	return gen.ExportFuelEntriesCSV200TextcsvResponse{
		Body: bytes.NewReader(body.Bytes()), ContentLength: int64(body.Len()),
		Headers: gen.ExportFuelEntriesCSV200ResponseHeaders{
			ContentDisposition: exporter.ContentDisposition(
				item.ID, requestDate(request.Params.From), requestDate(request.Params.To),
			),
		},
	}, nil
}

// DeleteFuelEntry deletes one owned fuel entry with optimistic concurrency.
func (s Server) DeleteFuelEntry(
	ctx context.Context, request gen.DeleteFuelEntryRequestObject,
) (gen.DeleteFuelEntryResponseObject, error) {
	owner, err := s.owner(ctx)
	if err != nil || s.entries == nil {
		return nil, unavailable(err)
	}
	version, err := security.ParseETag(request.Params.IfMatch)
	if err != nil {
		return nil, err
	}
	entryID := parseID(request.Id)
	current, err := s.entries.Get(ctx, owner, entryID)
	if err != nil {
		return nil, err
	}
	if current.RowVersion != version {
		return nil, security.ErrETagMismatch
	}
	_, err = s.entries.DeleteByID(ctx, owner, entryID, version)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, security.ErrETagMismatch
		}
		return nil, err
	}
	return gen.DeleteFuelEntry204Response{}, nil
}

// GetFuelEntry returns one owned fuel entry.
func (s Server) GetFuelEntry(
	ctx context.Context, request gen.GetFuelEntryRequestObject,
) (gen.GetFuelEntryResponseObject, error) {
	owner, err := s.owner(ctx)
	if err != nil || s.entries == nil {
		return nil, unavailable(err)
	}
	entry, err := s.entries.Get(ctx, owner, parseID(request.Id))
	if err != nil {
		return nil, err
	}
	return gen.GetFuelEntry200JSONResponse{FuelEntryJSONResponse: entryResponse(*entry)}, nil
}

// UpdateFuelEntry updates one owned fuel entry with optimistic concurrency.
func (s Server) UpdateFuelEntry(
	ctx context.Context, request gen.UpdateFuelEntryRequestObject,
) (gen.UpdateFuelEntryResponseObject, error) {
	owner, err := s.owner(ctx)
	if err != nil || s.entries == nil {
		return nil, unavailable(err)
	}
	version, err := security.ParseETag(request.Params.IfMatch)
	if err != nil {
		return nil, err
	}
	if request.Body == nil || request.Body.Status != nil && !request.Body.Status.Valid() {
		return nil, fuelentry.ErrInvalidInput
	}
	entryID := parseID(request.Id)
	current, err := s.entries.Get(ctx, owner, entryID)
	if err != nil {
		return nil, err
	}
	if current.RowVersion != version {
		return nil, security.ErrETagMismatch
	}
	input := mergeEntryPatch(current, request.Body)
	entry, err := s.entries.UpdateByID(ctx, owner, entryID, input, version)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, security.ErrETagMismatch
		}
		return nil, err
	}
	return gen.UpdateFuelEntry200JSONResponse{FuelEntryJSONResponse: entryResponse(*entry)}, nil
}

func mergeEntryPatch(current *fuelentry.Entry, body *gen.UpdateFuelEntryJSONRequestBody) fuelentry.Input {
	input := fuelentry.Input{
		OccurredAt:   current.OccurredAt,
		Distance:     ptrString(current.DistanceInput),
		DistanceUnit: ptrString(current.DistanceUnit),
		Volume:       ptrString(current.Volume),
		VolumeUnit:   ptrString(current.VolumeUnit),
		UnitPrice:    ptrString(current.UnitPrice),
		Currency:     ptrString(current.Currency),
		Notes:        ptrString(current.Notes),
		FillStatus:   current.FillStatus,
		VehicleMode:  current.VehicleMode,
		Tags:         current.Tags,
	}
	if body.OccurredOn != nil {
		input.OccurredAt = body.OccurredOn.Time
	}
	if body.Distance != nil {
		input.Distance = *body.Distance
	}
	if body.DistanceUnit != nil {
		input.DistanceUnit = string(*body.DistanceUnit)
	}
	if body.Quantity != nil {
		input.Volume = *body.Quantity
	}
	if body.Unit != nil {
		input.VolumeUnit = storeVolumeUnit(*body.Unit)
	}
	if body.Total != nil {
		input.UnitPrice = *body.Total
	}
	if body.Currency != nil {
		input.Currency = string(*body.Currency)
	}
	if body.Tags != nil {
		input.Tags = *body.Tags
	}
	return input
}

// GetMe returns the authenticated account profile.
func (s Server) GetMe(ctx context.Context, _ gen.GetMeRequestObject) (gen.GetMeResponseObject, error) {
	principal, err := auth.PrincipalFromContext(ctx)
	if err != nil || s.account == nil {
		return nil, unavailable(err)
	}
	user, err := s.account.CurrentUser(ctx, principal.UserID)
	if err != nil {
		return nil, err
	}
	return gen.GetMe200JSONResponse{MeJSONResponse: gen.MeJSONResponse{
		Id: string(user.ID), Email: openapi_types.Email(user.Email.String()),
	}}, nil
}

// GetStatistics returns the authenticated owner's aggregate statistics.
func (s Server) GetStatistics(
	ctx context.Context, request gen.GetStatisticsRequestObject,
) (gen.GetStatisticsResponseObject, error) {
	report, item, err := s.report(ctx, request.Params.From, request.Params.To)
	if err != nil {
		return nil, err
	}
	currency := gen.Currency(item.Currency)
	if !currency.Valid() {
		return nil, &problemStatusError{
			kind: "unsupported-currency", title: "Unsupported vehicle currency", status: http.StatusBadRequest,
		}
	}
	return gen.GetStatistics200JSONResponse{StatisticsJSONResponse: gen.StatisticsJSONResponse{
		TotalSpend:  apiDecimal(report.Summary.Spend[string(currency)].Spend),
		TotalVolume: apiDecimal(report.Summary.Fuel),
		Currency:    currency, Unit: apiVolumeUnit(string(item.VolumeUnit)),
	}}, nil
}

// GetStatisticsChartSeries returns the authenticated owner's chart points.
func (s Server) GetStatisticsChartSeries(
	ctx context.Context, request gen.GetStatisticsChartSeriesRequestObject,
) (gen.GetStatisticsChartSeriesResponseObject, error) {
	report, _, err := s.report(ctx, request.Params.From, request.Params.To)
	if err != nil {
		return nil, err
	}
	points := make([]struct {
		Date  gen.LocalDate `json:"date"`
		Value gen.Decimal   `json:"value"`
	}, 0, len(report.Chart.Points))
	for _, point := range report.Chart.Points {
		points = append(points, struct {
			Date  gen.LocalDate `json:"date"`
			Value gen.Decimal   `json:"value"`
		}{Date: gen.LocalDate{Time: point.At}, Value: apiDecimal(point.Value)})
	}
	return gen.GetStatisticsChartSeries200JSONResponse{ChartSeriesJSONResponse: gen.ChartSeriesJSONResponse{
		Points: points,
	}}, nil
}

// CreateToken issues a scoped personal access token.
func (s Server) CreateToken(
	ctx context.Context, request gen.CreateTokenRequestObject,
) (gen.CreateTokenResponseObject, error) {
	owner, err := s.owner(ctx)
	if err != nil || s.pat == nil || request.Body == nil {
		return nil, unavailable(err)
	}
	if request.Params.IdempotencyKey == "" {
		return nil, security.ErrIdempotencyKeyInvalid
	}
	scopes := make([]security.Scope, 0, len(request.Body.Scopes))
	for _, scope := range request.Body.Scopes {
		scopes = append(scopes, security.Scope(scope))
	}
	issued, err := s.pat.Issue(ctx, security.PATIssue{
		Principal: owner.String(), Name: request.Body.Name, Scopes: scopes,
	})
	if err != nil {
		return nil, err
	}
	return gen.CreateToken201JSONResponse{TokenJSONResponse: gen.TokenJSONResponse{
		Id: issued.Record.ID, Name: issued.Record.Name, Scopes: mapScopes(issued.Record.Scopes), CreatedAt: s.now(),
	}}, nil
}

// ListVehicles returns the authenticated owner's vehicles.
func (s Server) ListVehicles(
	ctx context.Context, request gen.ListVehiclesRequestObject,
) (gen.ListVehiclesResponseObject, error) {
	owner, err := s.owner(ctx)
	if err != nil || s.vehicles == nil {
		return nil, unavailable(err)
	}
	cursor, err := pageCursor(request.Params.Cursor)
	if err != nil {
		return nil, err
	}
	items, err := s.vehicles.List(ctx, owner)
	if err != nil {
		return nil, err
	}
	if cursor != nil {
		// Match the store's updated_at DESC, id DESC ordering, even if the anchor changed.
		for len(items) > 0 && (items[0].UpdatedAt.After(cursor.OccurredAt) ||
			items[0].UpdatedAt.Equal(cursor.OccurredAt) && bytes.Compare(items[0].ID[:], cursor.ID[:]) >= 0) {
			items = items[1:]
		}
	}
	var page gen.PageInfo
	if limit := int(listLimit(request.Params.Limit)); len(items) > limit {
		items = items[:limit]
		last := items[limit-1]
		page.NextCursor = new(store.EncodeCursor(store.Cursor{ID: last.ID, OccurredAt: last.UpdatedAt}))
	}
	result := make([]gen.Vehicle, 0, len(items))
	for _, item := range items {
		result = append(result, mapVehicle(item))
	}
	return gen.ListVehicles200JSONResponse{VehiclePageJSONResponse: gen.VehiclePageJSONResponse(
		gen.VehiclePage{Items: result, Page: page},
	)}, nil
}

// CreateVehicle creates an owned vehicle.
func (s Server) CreateVehicle(
	ctx context.Context, request gen.CreateVehicleRequestObject,
) (gen.CreateVehicleResponseObject, error) {
	owner, err := s.owner(ctx)
	if err != nil || s.vehicles == nil || request.Body == nil {
		return nil, unavailable(err)
	}
	if request.Params.IdempotencyKey == "" {
		return nil, security.ErrIdempotencyKeyInvalid
	}
	item, err := s.vehicles.Create(ctx, owner, vehicle.Input{
		Nickname: request.Body.Name, FuelType: "liquid", Currency: string(request.Body.Currency),
		DistanceUnit: "km", VolumeUnit: storeVolumeUnit(request.Body.FuelUnit), EconomyUnit: "distance_per_volume",
		Timezone: "UTC", Mode: "odometer",
	})
	if err != nil {
		return nil, err
	}
	return gen.CreateVehicle201JSONResponse{VehicleJSONResponse: vehicleResponse(item)}, nil
}

// GetVehicle returns one owned vehicle.
func (s Server) GetVehicle(
	ctx context.Context, request gen.GetVehicleRequestObject,
) (gen.GetVehicleResponseObject, error) {
	owner, err := s.owner(ctx)
	if err != nil || s.vehicles == nil {
		return nil, unavailable(err)
	}
	item, err := s.vehicles.Get(ctx, owner, parseID(request.Id))
	if err != nil {
		return nil, err
	}
	return gen.GetVehicle200JSONResponse{VehicleJSONResponse: vehicleResponse(item)}, nil
}

// UpdateVehicle changes an owned vehicle or its lifecycle status.
func (s Server) UpdateVehicle(
	ctx context.Context, request gen.UpdateVehicleRequestObject,
) (gen.UpdateVehicleResponseObject, error) {
	owner, err := s.owner(ctx)
	if err != nil || s.vehicles == nil || request.Body == nil {
		return nil, unavailable(err)
	}
	version, err := security.ParseETag(request.Params.IfMatch)
	if err != nil {
		return nil, err
	}
	var retired *bool
	if request.Body.Status != nil {
		retired = new(*request.Body.Status == gen.Archived)
	}
	current, err := s.vehicles.Patch(ctx, owner, parseID(request.Id), version, request.Body.Name, retired)
	if errors.Is(err, store.ErrConflict) {
		return nil, security.ErrETagMismatch
	}
	if err != nil {
		return nil, err
	}
	return gen.UpdateVehicle200JSONResponse{VehicleJSONResponse: vehicleResponse(current)}, nil
}

// ListVehicleFuelEntries returns a stable cursor page for one owned vehicle.
func (s Server) ListVehicleFuelEntries(
	ctx context.Context, request gen.ListVehicleFuelEntriesRequestObject,
) (gen.ListVehicleFuelEntriesResponseObject, error) {
	owner, err := s.owner(ctx)
	if err != nil || s.entries == nil {
		return nil, unavailable(err)
	}
	limit := listLimit(request.Params.Limit)
	cursor, err := pageCursor(request.Params.Cursor)
	if err != nil {
		return nil, err
	}
	tag := ptrString(request.Params.Tag)
	page, err := s.entries.ListByTag(ctx, owner, parseID(request.Id), tag, cursor, limit)
	if err != nil {
		return nil, err
	}
	items := make([]gen.FuelEntry, 0, len(page.Entries))
	for _, entry := range page.Entries {
		items = append(items, mapEntry(entry))
	}
	var next *string
	if page.NextCursor != nil {
		next = new(store.EncodeCursor(*page.NextCursor))
	}
	return gen.ListVehicleFuelEntries200JSONResponse{FuelEntryPageJSONResponse: gen.FuelEntryPageJSONResponse(
		gen.FuelEntryPage{Items: items, Page: gen.PageInfo{NextCursor: next}},
	)}, nil
}

// CreateVehicleFuelEntry creates an entry for an owned vehicle.
func (s Server) CreateVehicleFuelEntry(
	ctx context.Context, request gen.CreateVehicleFuelEntryRequestObject,
) (gen.CreateVehicleFuelEntryResponseObject, error) {
	owner, err := s.owner(ctx)
	if err != nil || s.entries == nil || request.Body == nil {
		return nil, unavailable(err)
	}
	if request.Params.IdempotencyKey == "" {
		return nil, security.ErrIdempotencyKeyInvalid
	}
	vehicleID := parseID(request.Id)
	vehicleMode, distanceUnit, err := s.apiEntryVehicleDefaults(ctx, owner, vehicleID)
	if err != nil {
		return nil, err
	}
	if request.Body.DistanceUnit != nil {
		distanceUnit = string(*request.Body.DistanceUnit)
	}
	var tags []string
	if request.Body.Tags != nil {
		tags = *request.Body.Tags
	}
	entry, err := s.entries.Create(ctx, owner, vehicleID, fuelentry.Input{
		OccurredAt: request.Body.OccurredOn.Time, Distance: ptrString(request.Body.Distance),
		DistanceUnit: distanceUnit, Volume: request.Body.Quantity,
		VolumeUnit: storeVolumeUnit(request.Body.Unit), UnitPrice: request.Body.Total,
		Currency: string(request.Body.Currency), FillStatus: "full",
		VehicleMode: vehicleMode, Tags: tags,
	})
	if err != nil {
		return nil, err
	}
	return gen.CreateVehicleFuelEntry201JSONResponse{FuelEntryJSONResponse: entryResponse(*entry)}, nil
}

func (s Server) apiEntryVehicleDefaults(
	ctx context.Context, owner, vehicleID uuid.UUID,
) (string, string, error) {
	if s.vehicles == nil {
		return "odometer", "km", nil
	}
	item, err := s.vehicles.Get(ctx, owner, vehicleID)
	if err != nil {
		return "", "", err
	}
	mode := string(item.Mode)
	if mode == "" {
		mode = "odometer"
	}
	unit := string(item.DistanceUnit)
	if unit == "" {
		unit = "km"
	}
	return mode, unit, nil
}

func unavailable(err error) error {
	if err != nil {
		return err
	}
	return ErrResourceHandlerUnavailable
}

func parseID(value string) uuid.UUID {
	id, err := uuid.Parse(value)
	if err != nil {
		return uuid.Nil
	}
	return id
}

func dateRange(from, until *gen.LocalDate, now time.Time) (time.Time, time.Time) {
	start := now.AddDate(-1, 0, 0).UTC()
	end := now.UTC()
	if from != nil {
		start = from.Time
	}
	if until != nil {
		end = until.AddDate(0, 0, 1)
	}
	return start, end
}

func ptrString(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func requestDate(value *gen.LocalDate) string {
	if value == nil {
		return ""
	}
	return value.Format("2006-01-02")
}

func resourceLocation(kind string, id uuid.UUID) string {
	return "/api/v1/" + kind + "/" + id.String()
}

func pageCursor(value *gen.Cursor) (*store.Cursor, error) {
	var cursor *store.Cursor
	if value != nil {
		decoded, err := store.DecodeCursor(*value)
		if err != nil {
			return nil, err
		}
		cursor = &decoded
	}
	return cursor, nil
}

func listLimit(value *gen.Limit) int32 {
	if value == nil {
		return 50
	}
	if *value < 1 {
		return 1
	}
	if *value > 100 {
		return 100
	}
	return int32(*value)
}

func vehicleResponse(item vehicle.Vehicle) gen.VehicleJSONResponse {
	return gen.VehicleJSONResponse{
		Body: mapVehicle(item),
		Headers: gen.VehicleResponseHeaders{
			ETag: security.ETag(item.Version), Location: resourceLocation("vehicles", item.ID),
		},
	}
}

func entryResponse(item fuelentry.Entry) gen.FuelEntryJSONResponse {
	return gen.FuelEntryJSONResponse{
		Body: mapEntry(item),
		Headers: gen.FuelEntryResponseHeaders{
			ETag: security.ETag(item.RowVersion), Location: resourceLocation("fuel-entries", item.ID),
		},
	}
}

func mapScopes(values []security.Scope) []gen.TokenScopes {
	result := make([]gen.TokenScopes, 0, len(values))
	for _, value := range values {
		result = append(result, gen.TokenScopes(value))
	}
	return result
}

var _ gen.StrictServerInterface = Server{}
