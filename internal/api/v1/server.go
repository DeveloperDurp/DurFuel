// Package v1 implements the authenticated generated API resource boundary.
package v1

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strconv"
	"strings"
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

type vehicleService interface {
	Create(context.Context, uuid.UUID, vehicle.Input) (vehicle.Vehicle, error)
	Get(context.Context, uuid.UUID, uuid.UUID) (vehicle.Vehicle, error)
	List(context.Context, uuid.UUID) ([]vehicle.Vehicle, error)
	ListActive(context.Context, uuid.UUID) ([]vehicle.Vehicle, error)
	Update(context.Context, uuid.UUID, uuid.UUID, vehicle.Input, int64) (vehicle.Vehicle, error)
	Retire(context.Context, uuid.UUID, uuid.UUID, int64) (vehicle.Vehicle, error)
	Reactivate(context.Context, uuid.UUID, uuid.UUID, int64) (vehicle.Vehicle, error)
}

type entryService interface {
	Create(context.Context, uuid.UUID, uuid.UUID, fuelentry.Input) (*fuelentry.Entry, error)
	Get(context.Context, uuid.UUID, uuid.UUID) (*fuelentry.Entry, error)
	List(context.Context, uuid.UUID, uuid.UUID, *store.Cursor, int32) (fuelentry.Page, error)
	ListByTag(context.Context, uuid.UUID, uuid.UUID, string, *store.Cursor, int32) (fuelentry.Page, error)
	UpdateByID(context.Context, uuid.UUID, uuid.UUID, fuelentry.Input, int64) (*fuelentry.Entry, error)
	DeleteByID(context.Context, uuid.UUID, uuid.UUID, int64) (*fuelentry.Impact, error)
}

type currentUserService interface {
	CurrentUser(context.Context, auth.UserID) (account.User, error)
}

type statsService interface {
	Report(context.Context, statistics.Request) (statistics.Report, error)
}

type exportService interface {
	Stream(context.Context, uuid.UUID, uuid.UUID, exporter.DateRange, io.Writer) error
}

// Server maps generated API requests to application services.
type Server struct {
	account    currentUserService
	vehicles   vehicleService
	entries    entryService
	statistics statsService
	exporter   exportService
	pat        *security.PATService
	now        func() time.Time
	cursor     CursorCodec
}

// Dependencies supplies application services to Server.
type Dependencies struct {
	Account    currentUserService
	Vehicles   vehicleService
	Entries    entryService
	Statistics statsService
	Exporter   exportService
	PAT        *security.PATService
	Now        func() time.Time
}

// NewServer constructs a generated API server from application services.
func NewServer(dependencies ...Dependencies) Server {
	fixedNow := time.Unix(0, 0).UTC()
	server := Server{
		now:    func() time.Time { return fixedNow },
		cursor: NewCursorCodec([]byte("fueltracker-api-cursor"), fixedNow, 24*time.Hour),
	}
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
		server.cursor = NewCursorCodec([]byte("fueltracker-api-cursor"), server.now().UTC(), 24*time.Hour)
	}
	return server
}

func (s Server) owner(ctx context.Context) (uuid.UUID, error) {
	principal, err := PrincipalFromContext(ctx)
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
	if err != nil || s.exporter == nil || s.vehicles == nil {
		return nil, unavailable(err)
	}
	vehicles, err := s.vehicles.ListActive(ctx, owner)
	if err != nil || len(vehicles) != 1 {
		return nil, unavailable(err)
	}
	from, until := dateRange(request.Params.From, request.Params.To, s.now())
	var body bytes.Buffer
	if err = s.exporter.Stream(ctx, owner, vehicles[0].ID,
		exporter.DateRange{From: from, Until: until}, &body); err != nil {
		return nil, err
	}
	return gen.ExportFuelEntriesCSV200TextcsvResponse{
		Body: bytes.NewReader(body.Bytes()), ContentLength: int64(body.Len()),
		Headers: gen.ExportFuelEntriesCSV200ResponseHeaders{
			ContentDisposition: exporter.ContentDisposition(
				vehicles[0].ID, requestDate(request.Params.From), requestDate(request.Params.To),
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
	version, err := parseVersion(request.Params.IfMatch)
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
	version, err := parseVersion(request.Params.IfMatch)
	if err != nil || request.Body == nil {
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
		input.OccurredAt = dateTime(body.OccurredOn)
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
	principal, err := PrincipalFromContext(ctx)
	if err != nil || s.account == nil {
		return nil, unavailable(err)
	}
	user, err := s.account.CurrentUser(ctx, principal.UserID)
	if err != nil {
		return nil, err
	}
	return gen.GetMe200JSONResponse{MeJSONResponse: gen.MeJSONResponse{
		Id: string(user.ID), Email: openapiEmail(user.Email.String()),
	}}, nil
}

// GetStatistics returns the authenticated owner's aggregate statistics.
func (s Server) GetStatistics(
	ctx context.Context, request gen.GetStatisticsRequestObject,
) (gen.GetStatisticsResponseObject, error) {
	report, err := s.report(ctx, request.Params.From, request.Params.To)
	if err != nil {
		return nil, err
	}
	return gen.GetStatistics200JSONResponse{StatisticsJSONResponse: gen.StatisticsJSONResponse{
		TotalSpend: report.Summary.Spend["USD"].Spend, TotalVolume: report.Summary.Fuel,
		Currency: gen.USD, Unit: gen.Liter,
	}}, nil
}

// GetStatisticsChartSeries returns the authenticated owner's chart points.
func (s Server) GetStatisticsChartSeries(
	ctx context.Context, request gen.GetStatisticsChartSeriesRequestObject,
) (gen.GetStatisticsChartSeriesResponseObject, error) {
	report, err := s.report(ctx, request.Params.From, request.Params.To)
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
		}{Date: gen.LocalDate{Time: point.At}, Value: point.Value})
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
	items, err := s.vehicles.List(ctx, owner)
	if err != nil {
		return nil, err
	}
	result := make([]gen.Vehicle, 0, len(items))
	for _, item := range items {
		result = append(result, mapVehicle(item))
	}
	return gen.ListVehicles200JSONResponse{VehiclePageJSONResponse: gen.VehiclePageJSONResponse(
		gen.VehiclePage{Items: result, Page: gen.PageInfo{}},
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
		DistanceUnit: "km", VolumeUnit: string(request.Body.FuelUnit), EconomyUnit: "distance_per_volume",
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
	version, err := parseVersion(request.Params.IfMatch)
	if err != nil {
		return nil, err
	}
	current, err := s.vehicles.Get(ctx, owner, parseID(request.Id))
	if err != nil {
		return nil, err
	}
	switch {
	case request.Body.Status == nil:
		name := current.Nickname
		if request.Body.Name != nil {
			name = *request.Body.Name
		}
		current, err = s.vehicles.Update(ctx, owner, current.ID, vehicle.Input{
			Nickname: name, FuelType: string(current.FuelType), Currency: string(current.Currency),
			DistanceUnit: string(current.DistanceUnit), VolumeUnit: string(current.VolumeUnit),
			EconomyUnit: string(current.EconomyUnit), Timezone: current.Timezone, Mode: string(current.Mode),
		}, version)
	case *request.Body.Status == gen.Archived:
		current, err = s.vehicles.Retire(ctx, owner, current.ID, version)
	default:
		current, err = s.vehicles.Reactivate(ctx, owner, current.ID, version)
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
	var cursor *store.Cursor
	if request.Params.Cursor != nil {
		decoded, decodeErr := s.decodeStoreCursor(*request.Params.Cursor)
		if decodeErr != nil {
			return nil, decodeErr
		}
		cursor = &decoded
	}
	tag := ""
	if request.Params.Tag != nil {
		tag = *request.Params.Tag
	}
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
		encoded, encodeErr := s.encodeStoreCursor(*page.NextCursor)
		if encodeErr != nil {
			return nil, encodeErr
		}
		next = &encoded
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
		OccurredAt: dateTime(&request.Body.OccurredOn), Distance: ptrString(request.Body.Distance),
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

func parseVersion(value string) (int64, error) {
	trimmed := strings.TrimSpace(value)
	if len(trimmed) < 3 || trimmed[0] != '"' || trimmed[len(trimmed)-1] != '"' {
		return 0, security.ErrETagMismatch
	}
	version, err := strconv.ParseInt(trimmed[1:len(trimmed)-1], 10, 64)
	if err != nil || version < 1 {
		return 0, security.ErrETagMismatch
	}
	return version, nil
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

func dateTime(value *gen.LocalDate) time.Time {
	if value == nil {
		return time.Time{}
	}
	return value.Time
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
	parsed, err := strconv.ParseInt(strconv.Itoa(*value), 10, 32)
	if err != nil {
		return 100
	}
	return int32(parsed)
}

func vehicleResponse(item vehicle.Vehicle) gen.VehicleJSONResponse {
	return gen.VehicleJSONResponse{
		Body: mapVehicle(item),
		Headers: gen.VehicleResponseHeaders{
			ETag: ETag(item.Version), Location: resourceLocation("vehicles", item.ID),
		},
	}
}

func entryResponse(item fuelentry.Entry) gen.FuelEntryJSONResponse {
	return gen.FuelEntryJSONResponse{
		Body: mapEntry(item),
		Headers: gen.FuelEntryResponseHeaders{
			ETag: ETag(item.RowVersion), Location: resourceLocation("fuel-entries", item.ID),
		},
	}
}
func openapiEmail(value string) openapi_types.Email { return openapi_types.Email(value) }
func mapScopes(values []security.Scope) []gen.TokenScopes {
	result := make([]gen.TokenScopes, 0, len(values))
	for _, value := range values {
		result = append(result, gen.TokenScopes(value))
	}
	return result
}

func (s Server) encodeStoreCursor(cursor store.Cursor) (string, error) {
	return s.cursor.Encode(Cursor{Key: cursor.ID.String(), Version: cursor.OccurredAt.UnixNano()})
}

func (s Server) decodeStoreCursor(value string) (store.Cursor, error) {
	cursor, err := s.cursor.Decode(value)
	if err != nil {
		return store.Cursor{}, err
	}
	id, err := uuid.Parse(cursor.Key)
	if err != nil {
		return store.Cursor{}, ErrInvalidCursor
	}
	return store.Cursor{OccurredAt: time.Unix(0, cursor.Version).UTC(), ID: id}, nil
}

var _ gen.StrictServerInterface = Server{}
