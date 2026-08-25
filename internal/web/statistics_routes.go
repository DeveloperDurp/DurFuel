package web

import (
	"embed"
	"encoding/json"
	"html/template"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"gitlab.com/fueltracker/fueltracker/internal/statistics"
)

//go:embed templates/statistics.html
var statisticsTemplates embed.FS

// StatisticsConfig supplies the report calculation seam.
type StatisticsConfig struct{ Service *statistics.Service }

// StatisticsRoutes serves owner-scoped vehicle reports.
type StatisticsRoutes struct {
	service *statistics.Service
	tmpl    *template.Template
}

// NewStatisticsRoutes constructs the report HTML boundary.
func NewStatisticsRoutes(config StatisticsConfig) http.Handler {
	tmpl := template.Must(template.New("statistics.html").Funcs(template.FuncMap{
		"chartData": func(id, title, summary string, points []statistics.Point) chartData {
			return chartData{ID: id, Title: title, Summary: summary, Points: points}
		},
	}).ParseFS(statisticsTemplates, "templates/statistics.html"))
	return &StatisticsRoutes{service: config.Service, tmpl: tmpl}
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
	payload, err := json.Marshal(report)
	if err != nil {
		http.Error(writer, "report unavailable", http.StatusInternalServerError)
		return
	}
	data := statisticsPage{Report: report, Payload: string(payload), VehicleID: vehicleID, Query: query}
	status := http.StatusOK
	name := "statistics"
	if isHX(request) {
		name = "statistics-fragment"
	}
	writer.Header().Set("Content-Type", "text/html; charset=utf-8")
	writer.WriteHeader(status)
	if executeErr := routes.tmpl.ExecuteTemplate(writer, name, data); executeErr != nil {
		return
	}
}

type statisticsPage struct {
	Query     statistics.Request
	Payload   string
	Report    statistics.Report
	VehicleID uuid.UUID
}

type chartData struct {
	ID      string
	Title   string
	Summary string
	Points  []statistics.Point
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
