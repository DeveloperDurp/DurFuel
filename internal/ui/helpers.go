// Package ui provides type-safe templ HTML layouts, components, and pages.
package ui

import (
	"fmt"
	"math/big"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/a-h/templ"
	"github.com/google/uuid"

	"gitlab.com/fueltracker/fueltracker/internal/security"
	"gitlab.com/fueltracker/fueltracker/internal/statistics"
	"gitlab.com/fueltracker/fueltracker/internal/vehicle"
)

// Render writes a templ component with HTML content type and status code.
func Render(writer http.ResponseWriter, request *http.Request, status int, component templ.Component) error {
	writer.Header().Set("Content-Type", "text/html; charset=utf-8")
	if request.Header.Get("HX-Request") == "true" {
		writer.Header().Set("Vary", "HX-Request")
	}
	writer.WriteHeader(status)
	return component.Render(request.Context(), writer)
}

// PtrString returns the dereferenced string or empty string when nil.
func PtrString(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

// PtrIntString formats an optional int pointer for form inputs.
func PtrIntString(value *int) string {
	if value == nil {
		return ""
	}
	return strconv.Itoa(*value)
}

// VehicleSubtitle formats optional year, make, and model into a clean subtitle.
func VehicleSubtitle(item vehicle.Vehicle) string {
	parts := make([]string, 0, 3)
	if item.Year != nil && *item.Year > 0 {
		parts = append(parts, strconv.Itoa(*item.Year))
	}
	if item.Make != nil && strings.TrimSpace(*item.Make) != "" {
		parts = append(parts, strings.TrimSpace(*item.Make))
	}
	if item.Model != nil && strings.TrimSpace(*item.Model) != "" {
		parts = append(parts, strings.TrimSpace(*item.Model))
	}
	return strings.Join(parts, " ")
}

// ModeLabel formats a tracking mode for display.
func ModeLabel(mode string) string {
	switch mode {
	case "odometer":
		return "Odometer"
	case "trip":
		return "Trip distance"
	default:
		if mode == "" {
			return "Odometer"
		}
		return mode
	}
}

// DistanceUnitLabel formats a distance unit code for display.
func DistanceUnitLabel(unit string) string {
	switch unit {
	case "mi":
		return "mi"
	case "km":
		return "km"
	default:
		return unit
	}
}

// VolumeUnitLabel formats a volume unit code for display.
func VolumeUnitLabel(unit string) string {
	switch unit {
	case "gal_us":
		return "US gal"
	case "gal_imp":
		return "Imp gal"
	case "l":
		return "L"
	default:
		return unit
	}
}

// UnitsSummary formats a vehicle's distance, volume, and currency units.
func UnitsSummary(item vehicle.Vehicle) string {
	parts := []string{
		DistanceUnitLabel(string(item.DistanceUnit)) + " / " + VolumeUnitLabel(string(item.VolumeUnit)),
	}
	if item.Currency != "" {
		parts = append(parts, string(item.Currency))
	}
	return strings.Join(parts, " · ")
}

// FillStatusVariant maps a fuel entry fill status to a design-system badge variant.
func FillStatusVariant(status string) string {
	switch status {
	case "full":
		return "ok"
	case "partial":
		return "warn"
	case "missed":
		return "err"
	default:
		return "neutral"
	}
}

// FormatDateTime formats a timestamp for ledger displays.
func FormatDateTime(at time.Time) string {
	return at.Format("02 Jan 2006, 15:04")
}

// FormatISODate formats a date as YYYY-MM-DD.
func FormatISODate(at time.Time) string {
	return at.Format("2006-01-02")
}

// FormatOptionalTime formats a pointer timestamp or returns a fallback label.
func FormatOptionalTime(at *time.Time, layout, fallback string) string {
	if at == nil || at.IsZero() {
		return fallback
	}
	return at.Format(layout)
}

// FormatZeroableTime formats a value timestamp or returns a fallback label.
func FormatZeroableTime(at time.Time, layout, fallback string) string {
	if at.IsZero() {
		return fallback
	}
	return at.Format(layout)
}

// VehiclePath builds a vehicle-scoped path cleanly.
func VehiclePath(id uuid.UUID, suffix string) string {
	return "/vehicles/" + id.String() + suffix
}

// EntryPath builds a fuel-entry path cleanly.
func EntryPath(vehicleID, entryID uuid.UUID, suffix string) string {
	return "/vehicles/" + vehicleID.String() + "/fuel-entries/" + entryID.String() + suffix
}

// AllScopes returns the ordered list of personal access token scopes.
func AllScopes() []security.Scope {
	return []security.Scope{
		security.ScopeVehiclesRead,
		security.ScopeVehiclesWrite,
		security.ScopeFuelEntriesRead,
		security.ScopeFuelEntriesWrite,
		security.ScopeStatsRead,
		security.ScopeExportsRead,
	}
}

// ScopeDescription returns a human explanation for each PAT scope.
func ScopeDescription(scope security.Scope) string {
	switch scope {
	case security.ScopeVehiclesRead:
		return "Read vehicle profiles and unit settings"
	case security.ScopeVehiclesWrite:
		return "Create, update, retire, and reactivate vehicles"
	case security.ScopeFuelEntriesRead:
		return "Read chronological fuel history and entry details"
	case security.ScopeFuelEntriesWrite:
		return "Record, edit, and delete fuel entries"
	case security.ScopeStatsRead:
		return "Read economy, distance, and spend statistics"
	case security.ScopeExportsRead:
		return "Download authoritative CSV exports"
	default:
		return string(scope)
	}
}

// FormatInt converts an integer to decimal text.
func FormatInt(value int) string {
	return strconv.Itoa(value)
}

// FormatInt64 converts a 64-bit integer to decimal text.
func FormatInt64(value int64) string {
	return strconv.FormatInt(value, 10)
}

// FormatDecimal rounds a numeric string to at most 2 decimal places for UI display.
func FormatDecimal(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "—"
	}
	rat, ok := new(big.Rat).SetString(trimmed)
	if !ok {
		return trimmed
	}
	formatted := strings.TrimRight(strings.TrimRight(rat.FloatString(2), "0"), ".")
	if formatted == "" || formatted == "-0" {
		return "0"
	}
	return formatted
}

// FormatMeasure joins a numeric reading and optional unit cleanly.
func FormatMeasure(value, unit *string) string {
	raw := strings.TrimSpace(PtrString(value))
	if raw == "" {
		return "—"
	}
	formatted := FormatDecimal(raw)
	unitText := strings.TrimSpace(PtrString(unit))
	if unitText == "" {
		return formatted
	}
	return formatted + " " + unitText
}

// FuelHistoryQuery builds an encoded query string for fuel history pagination.
func FuelHistoryQuery(cursor, status, mode string) string {
	values := url.Values{}
	if cursor != "" {
		values.Set("cursor", cursor)
	}
	if status != "" {
		values.Set("status", status)
	}
	if mode != "" {
		values.Set("mode", mode)
	}
	encoded := values.Encode()
	if encoded == "" {
		return ""
	}
	return "?" + encoded
}

// RoundReportForDisplay returns a copy of a statistics report with all decimal strings
// formatted through FormatDecimal so charts and accessible tables share one exact projection.
func RoundReportForDisplay(report statistics.Report) statistics.Report {
	out := report
	out.Summary.AverageEconomy = formatChartDecimal(report.Summary.AverageEconomy)
	out.Summary.LastEconomy = formatChartDecimal(report.Summary.LastEconomy)
	out.Summary.BestEconomy = formatChartDecimal(report.Summary.BestEconomy)
	out.Summary.Distance = formatChartDecimal(report.Summary.Distance)
	out.Summary.Fuel = formatChartDecimal(report.Summary.Fuel)
	if len(report.Summary.Spend) > 0 {
		spend := make(map[string]statistics.CurrencySummary, len(report.Summary.Spend))
		for currency, item := range report.Summary.Spend {
			spend[currency] = statistics.CurrencySummary{
				Spend:           formatChartDecimal(item.Spend),
				AveragePrice:    formatChartDecimal(item.AveragePrice),
				CostPerDistance: formatChartDecimal(item.CostPerDistance),
			}
		}
		out.Summary.Spend = spend
	}
	out.Chart.Points = roundPoints(report.Chart.Points)
	out.Table.Rows = roundPoints(report.Table.Rows)
	out.Rolling = roundPoints(report.Rolling)
	out.Odometer = roundPoints(report.Odometer)
	if len(report.Months) > 0 {
		months := make([]statistics.MonthBucket, len(report.Months))
		for i, month := range report.Months {
			monthCopy := month
			monthCopy.Distance = formatChartDecimal(month.Distance)
			monthCopy.Fuel = formatChartDecimal(month.Fuel)
			monthCopy.Economy = formatChartDecimal(month.Economy)
			if len(month.Spend) > 0 {
				monthSpend := make(map[string]string, len(month.Spend))
				for currency, amount := range month.Spend {
					monthSpend[currency] = formatChartDecimal(amount)
				}
				monthCopy.Spend = monthSpend
			}
			months[i] = monthCopy
		}
		out.Months = months
	}
	return out
}

func roundPoints(points []statistics.Point) []statistics.Point {
	if len(points) == 0 {
		return points
	}
	out := make([]statistics.Point, len(points))
	for i, point := range points {
		pointCopy := point
		pointCopy.Value = formatChartDecimal(point.Value)
		pointCopy.Distance = formatChartDecimal(point.Distance)
		pointCopy.Fuel = formatChartDecimal(point.Fuel)
		out[i] = pointCopy
	}
	return out
}

func formatChartDecimal(raw string) string {
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	return FormatDecimal(raw)
}

// RowRange formats a 1-indexed spreadsheet row range starting at row 2.
func RowRange(count int) string {
	if count <= 0 {
		return "None"
	}
	return fmt.Sprintf("2–%d", count+1)
}
