package web

import (
	"cmp"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"gitlab.com/fueltracker/fueltracker/internal/statistics"
	"gitlab.com/fueltracker/fueltracker/internal/ui"
	"gitlab.com/fueltracker/fueltracker/internal/vehicle"
)

// StatisticsConfig supplies the report calculation seam.
type StatisticsConfig struct {
	Service *statistics.Service
	CSRF    CSRF
}

// StatisticsRoutes serves owner-scoped vehicle reports.
type StatisticsRoutes struct{ StatisticsConfig }

// NewStatisticsRoutes constructs the report HTML boundary.
func NewStatisticsRoutes(config StatisticsConfig) http.Handler {
	return &StatisticsRoutes{config}
}

func (routes *StatisticsRoutes) ServeHTTP(writer http.ResponseWriter, request *http.Request) {
	owner, err := ownerID(request)
	if err != nil {
		http.Error(writer, "authentication required", http.StatusUnauthorized)
		return
	}
	parts := strings.Split(strings.TrimPrefix(request.URL.Path, "/"), "/")
	if len(parts) != 3 || parts[0] != "vehicles" || parts[2] != "statistics" {
		http.NotFound(writer, request)
		return
	}
	if request.Method != http.MethodGet {
		http.Error(writer, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	vehicleID, err := uuid.Parse(parts[1])
	if err != nil {
		http.NotFound(writer, request)
		return
	}
	query, err := reportQuery(request, owner, vehicleID)
	if err != nil {
		http.Error(writer, "invalid report range", http.StatusBadRequest)
		return
	}
	report, err := routes.Service.Report(request.Context(), query)
	if err != nil {
		http.Error(writer, "report unavailable", http.StatusInternalServerError)
		return
	}
	displayReport := ui.RoundReportForDisplay(report)
	payload, err := json.Marshal(displayReport)
	if err != nil {
		http.Error(writer, "report unavailable", http.StatusInternalServerError)
		return
	}
	hx := isHX(request)
	props := ui.StatisticsPageProps{
		CSRF:      routes.CSRF.Token(request),
		VehicleID: vehicleID,
		Query:     query,
		Report:    displayReport,
		Payload:   string(payload),
		IsHTMX:    hx,
	}
	component := ui.StatisticsPage(props)
	if hx {
		component = ui.StatisticsReportFragment(props)
	}
	renderComponent(writer, request, http.StatusOK, component)
}

func reportQuery(request *http.Request, owner, vehicleID uuid.UUID) (statistics.Request, error) {
	from, until := request.URL.Query().Get("from"), request.URL.Query().Get("until")
	if from == "" {
		from = time.Now().UTC().AddDate(-1, 0, 0).Format("2006-01-02")
	}
	if until == "" {
		until = time.Now().UTC().AddDate(0, 0, 1).Format("2006-01-02")
	}
	start, err := time.Parse("2006-01-02", from)
	if err != nil {
		return statistics.Request{}, err
	}
	end, err := time.Parse("2006-01-02", until)
	if err != nil {
		return statistics.Request{}, err
	}
	values := request.URL.Query()
	mode := statistics.ModeOdometer
	if values.Get("mode") == string(statistics.ModeTrip) {
		mode = statistics.ModeTrip
	}
	if !start.Before(end) {
		return statistics.Request{}, statistics.ErrInvalidRange
	}
	distance, err := vehicle.ParseDistanceUnit(cmp.Or(values.Get("distance"), "km"))
	if err != nil {
		return statistics.Request{}, err
	}
	volume, err := vehicle.ParseVolumeUnit(cmp.Or(values.Get("volume"), "l"))
	if err != nil {
		return statistics.Request{}, err
	}
	economy, err := vehicle.ParseEconomyUnit(cmp.Or(values.Get("economy"), "distance_per_volume"))
	if err != nil {
		return statistics.Request{}, err
	}
	return statistics.Request{
		From: start, Until: end, OwnerID: owner, VehicleID: vehicleID, Mode: mode,
		DistanceUnit: string(distance), VolumeUnit: string(volume), EconomyUnit: string(economy),
		RollingWindow: 30 * 24 * time.Hour, Location: time.UTC,
	}, nil
}
