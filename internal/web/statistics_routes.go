package web

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"gitlab.com/fueltracker/fueltracker/internal/statistics"
	"gitlab.com/fueltracker/fueltracker/internal/ui"
)

// StatisticsConfig supplies the report calculation seam.
type StatisticsConfig struct{ Service *statistics.Service }

// StatisticsRoutes serves owner-scoped vehicle reports.
type StatisticsRoutes struct {
	service *statistics.Service
}

// NewStatisticsRoutes constructs the report HTML boundary.
func NewStatisticsRoutes(config StatisticsConfig) http.Handler {
	return &StatisticsRoutes{service: config.Service}
}

func (routes *StatisticsRoutes) ServeHTTP(writer http.ResponseWriter, request *http.Request) {
	owner, err := ownerID(request)
	if err != nil {
		http.Error(writer, "authentication required", http.StatusUnauthorized)
		return
	}
	rawVehicleID := request.PathValue("id")
	if rawVehicleID == "" {
		parts := strings.Split(strings.Trim(request.URL.Path, "/"), "/")
		if len(parts) == 3 {
			rawVehicleID = parts[1]
		}
	}
	vehicleID, err := uuid.Parse(rawVehicleID)
	if err != nil {
		http.NotFound(writer, request)
		return
	}
	query, err := reportQuery(request, owner, vehicleID)
	if err != nil {
		http.Error(writer, "invalid report range", http.StatusBadRequest)
		return
	}
	report, err := routes.service.Report(request.Context(), query)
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
	csrf := ""
	if cookie, cookieErr := request.Cookie(csrfCookie); cookieErr == nil {
		csrf = cookie.Value
	}
	hx := isHX(request)
	props := ui.StatisticsPageProps{
		CSRF:      csrf,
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
	if renderErr := ui.Render(writer, request, http.StatusOK, component); renderErr != nil {
		return
	}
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
	distance, volume, economy := values.Get("distance"), values.Get("volume"), values.Get("economy")
	if distance == "" {
		distance = "km"
	}
	if volume == "" {
		volume = "l"
	}
	if economy == "" {
		economy = "distance_per_volume"
	}
	return statistics.Request{
		From: start, Until: end, OwnerID: owner, VehicleID: vehicleID, Mode: mode,
		DistanceUnit: distance, VolumeUnit: volume, EconomyUnit: economy,
		RollingWindow: 30 * 24 * time.Hour, Location: time.UTC,
	}, nil
}

var _ http.Handler = (*StatisticsRoutes)(nil)
