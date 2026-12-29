// Package fuelcalc computes trustworthy fuel-history intervals and aggregates.
package fuelcalc

import (
	"time"

	"gitlab.com/fueltracker/fueltracker/internal/domain"
)

// Mode selects odometer-anchor or entered-trip distance calculation.
type Mode uint8

// Calculation modes supported by the engine.
const (
	Odometer Mode = iota + 1
	Trip
)

// Event is one authoritative chronological fuel-history marker.
type Event struct { //nolint:govet // event layout mirrors the authoritative domain boundary.
	ID           domain.FillID
	VehicleID    domain.VehicleID
	OccurredOn   time.Time
	Epoch        string
	Status       domain.FillStatus
	Missed       bool
	Mode         Mode
	Odometer     domain.Distance
	TripDistance domain.Distance
	Volume       domain.Volume
	Total        domain.Money
}

// Config supplies a fallback mode for events without one and an optional rolling window.
type Config struct {
	Mode          Mode
	RollingWindow time.Duration
}

// GapReason labels why an interval cannot produce economy.
type GapReason string

// Explicit calculation-gap labels.
const (
	GapFirstBaseline    GapReason = "first_baseline"
	GapMissedMarker     GapReason = "missed_marker"
	GapOdometerRollback GapReason = "odometer_rollback"
	GapEpochBoundary    GapReason = "epoch_boundary"
	GapZeroDistance     GapReason = "zero_distance"
	GapZeroVolume       GapReason = "zero_volume"
	GapMissingDistance  GapReason = "missing_distance"
	GapVehicleBoundary  GapReason = "vehicle_boundary"
	GapPartialTail      GapReason = "partial_tail"
)

// Gap is empty only when the interval is valid.
type Gap struct{ Reason GapReason }

// Valid reports whether no gap was recorded.
func (g Gap) Valid() bool { return g.Reason == "" }

// Purchase groups spend and the matching priced volume in liters for one currency.
type Purchase struct {
	Spend  domain.Decimal
	Volume domain.Decimal
}

// Interval is the result assigned to one ending event.
type Interval struct {
	Purchases map[string]Purchase
	EndingID  domain.FillID
	VehicleID domain.VehicleID
	StartedAt time.Time
	EndedAt   time.Time
	Distance  domain.Decimal
	Volume    domain.Decimal
	Spend     domain.Decimal
	Currency  domain.Currency
	Economy   domain.Decimal
	Gap       Gap
}

// Totals contains ratio-of-totals and currency-separated cost results.
type Totals struct {
	Distance           domain.Decimal
	Volume             domain.Decimal
	DistanceByCurrency map[string]domain.Decimal
	VolumeByCurrency   map[string]domain.Decimal
	Spend              map[string]domain.Decimal
	Economy            domain.Decimal
	PricePerVolume     map[string]domain.Decimal
	CostPerDistance    map[string]domain.Decimal
}

// SeriesPoint is one rolling-window result at an ending event.
type SeriesPoint struct {
	At        time.Time
	VehicleID domain.VehicleID
	Distance  domain.Decimal
	Volume    domain.Decimal
	Economy   domain.Decimal
	Gap       Gap
}

// Result contains all recomputed interval and aggregate projections.
type Result struct {
	Intervals []Interval
	Totals    Totals
	Rolling   []SeriesPoint
}
