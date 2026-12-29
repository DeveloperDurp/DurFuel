// Package csvio provides bounded, typed CSV portability for fuel records.
package csvio

import (
	"fmt"
	"time"

	"gitlab.com/fueltracker/fueltracker/internal/domain"
)

const (
	// SchemaVersion is the current CSV schema version.
	SchemaVersion           = "1"
	hardMaxFileBytes  int64 = 10 << 20
	hardMaxRowBytes   int64 = 256 << 10
	hardMaxFieldBytes       = 64 << 10
	hardMaxRows             = 100_000
)

const (
	colSchemaVersion = iota
	colVehicleID
	colVehicleName
	colOccurrenceTime
	colLocalDate
	colOffsetMinutes
	colTrackingMode
	colDistance
	colDistanceUnit
	colOdometer
	colOdometerUnit
	colVolume
	colVolumeUnit
	colTotalPrice
	colUnitPrice
	colCurrency
	colFillStatus
	colFuelType
	colStation
	colCityPercentage
	colTags
	colNotes
)

var columns = []string{
	colSchemaVersion: "schema_version", colVehicleID: "vehicle_id", colVehicleName: "vehicle_name",
	colOccurrenceTime: "occurrence_time", colLocalDate: "local_date", colOffsetMinutes: "offset_minutes",
	colTrackingMode: "tracking_mode", colDistance: "distance", colDistanceUnit: "distance_unit",
	colOdometer: "odometer", colOdometerUnit: "odometer_unit", colVolume: "volume",
	colVolumeUnit: "volume_unit", colTotalPrice: "total_price", colUnitPrice: "unit_price",
	colCurrency: "currency", colFillStatus: "fill_status", colFuelType: "fuel_type",
	colStation: "station", colCityPercentage: "city_percentage", colTags: "tags",
	colNotes: "notes",
}

// Limits bounds untrusted CSV input.
type Limits struct {
	MaxFileBytes  int64
	MaxRowBytes   int64
	MaxFieldBytes int
	MaxRows       int
}

// Options configures CSV parsing.
type Options struct{ Limits Limits }

// DefaultOptions returns bounded production defaults.
func DefaultOptions() Options {
	return Options{Limits: hardLimits()}
}

func hardLimits() Limits {
	return Limits{
		MaxFileBytes: hardMaxFileBytes, MaxRowBytes: hardMaxRowBytes,
		MaxFieldBytes: hardMaxFieldBytes, MaxRows: hardMaxRows,
	}
}

// LocalDate is the calendar date associated with an occurrence.
type LocalDate struct{ value time.Time }

// LocalDateFromTime returns the calendar date in the occurrence's own time zone.
func LocalDateFromTime(value time.Time) LocalDate {
	return LocalDate{value: time.Date(value.Year(), value.Month(), value.Day(), 0, 0, 0, 0, time.UTC)}
}

func newLocalDate(raw string) (LocalDate, error) {
	value, err := time.Parse(time.DateOnly, raw)
	if err != nil {
		return LocalDate{}, fmt.Errorf("invalid local date %q", raw)
	}
	return LocalDate{value: value}, nil
}

func (d LocalDate) String() string { return d.value.Format(time.DateOnly) }

// TrackingMode selects the tracking measurement.
type TrackingMode uint8

const (
	// TrackingDistance identifies trip-distance tracking.
	TrackingDistance TrackingMode = iota + 1
	// TrackingOdometer identifies odometer tracking.
	TrackingOdometer
	// TrackingNone identifies a fill recorded without a distance measurement.
	TrackingNone
)

func (m TrackingMode) String() string {
	switch m {
	case TrackingDistance:
		return "distance"
	case TrackingOdometer:
		return "odometer"
	case TrackingNone:
		return "none"
	default:
		return ""
	}
}

// FillStatus describes fill completeness.
type FillStatus uint8

const (
	// FillFull identifies a full fill.
	FillFull FillStatus = iota + 1
	// FillPartial identifies a partial fill.
	FillPartial
	// FillMissed identifies a missed fill.
	FillMissed
)

func (s FillStatus) String() string {
	switch s {
	case FillFull:
		return "full"
	case FillPartial:
		return "partial"
	case FillMissed:
		return "missed"
	default:
		return ""
	}
}

// Record is one fully mapped portable fuel record.
//
//nolint:govet // field layout follows the stable portable record contract.
type Record struct {
	VehicleID     domain.VehicleID
	VehicleName   string
	Occurrence    domain.OccurrenceTime
	LocalDate     LocalDate
	OffsetMinutes int
	TrackingMode  TrackingMode
	Distance      *domain.Distance
	Odometer      *domain.Distance
	Volume        *domain.Volume
	TotalPrice    *domain.Money
	UnitPrice     *domain.Money
	Currency      domain.Currency
	Status        FillStatus
	FuelType      string
	Station       string
	CityPercent   *domain.Decimal
	Tags          []string
	Notes         string
}

// Advisory reports a duplicate fingerprint without rejecting a row.
//
//nolint:govet // advisory fields are kept in report-facing order.
type Advisory struct {
	Row         int
	Fingerprint string
	Message     string
}

// Report contains streamed row and advisory counts.
//
//nolint:govet // report fields are kept in API-facing order.
type Report struct {
	Rows       int
	Advisories []Advisory
}

// RowError identifies a one-based CSV row and optional field failure.
//
//nolint:govet // error fields are kept in diagnostic order.
type RowError struct {
	Row   int
	Field string
	Code  string
	Err   error
}

func (e *RowError) Error() string {
	if e.Field == "" {
		return fmt.Sprintf("row %d: %s", e.Row, e.Code)
	}
	return fmt.Sprintf("row %d, %s: %s", e.Row, e.Field, e.Code)
}

func (e *RowError) Unwrap() error { return e.Err }

// Sink consumes one validated record.
type Sink func(Record) error
