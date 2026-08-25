// Package csvio provides bounded, typed CSV portability for fuel records.
package csvio

import (
	"errors"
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

var columns = []string{
	"schema_version", "vehicle_id", "vehicle_name", "occurrence_time", "local_date", "offset_minutes",
	"tracking_mode", "distance", "distance_unit", "odometer", "odometer_unit", "volume", "volume_unit",
	"total_price", "unit_price", "currency", "fill_status", "fuel_type", "station", "city_percentage", "tags", "notes",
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

// Text is a transport-safe text value.
type Text struct{ value string }

// NewText constructs a text value.
func NewText(value string) Text { return Text{value: value} }
func (t Text) String() string   { return t.value }

// LocalDate is the calendar date associated with an occurrence.
type LocalDate struct{ value time.Time }

func newLocalDate(raw string) (LocalDate, error) {
	value, err := time.Parse("2006-01-02", raw)
	if err != nil || value.Format("2006-01-02") != raw {
		return LocalDate{}, fmt.Errorf("invalid local date %q", raw)
	}
	return LocalDate{value: value}, nil
}

func (d LocalDate) String() string { return d.value.Format("2006-01-02") }

// TrackingMode selects distance or odometer tracking.
type TrackingMode uint8

const (
	// TrackingDistance identifies trip-distance tracking.
	TrackingDistance TrackingMode = iota + 1
	// TrackingOdometer identifies odometer tracking.
	TrackingOdometer
)

func (m TrackingMode) String() string {
	if m == TrackingDistance {
		return "distance"
	}
	return "odometer"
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
	VehicleName   Text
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
	FuelType      Text
	Station       Text
	CityPercent   *domain.Decimal
	Tags          []Text
	Notes         Text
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

// AsRowError extracts a row-numbered parse error through wrapped errors.
func AsRowError(err error, target **RowError) bool {
	return errors.As(err, target)
}

// Sink consumes one validated record.
type Sink func(Record) error
