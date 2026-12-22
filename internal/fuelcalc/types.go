// Package fuelcalc computes trustworthy fuel-history intervals and aggregates.
package fuelcalc

import (
	"math/big"
	"strings"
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
	Odometer     domain.Distance
	TripDistance domain.Distance
	Volume       domain.Volume
	Total        domain.Money
}

// Config controls distance mode and optional series bucket widths.
type Config struct {
	Mode          Mode
	RollingWindow time.Duration
	Period        time.Duration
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

// Decimal is an exact calculation value with display-only six-place formatting.
type Decimal struct{ rat *big.Rat }

func zero() Decimal { return Decimal{rat: new(big.Rat)} }

func (d Decimal) String() string {
	if d.rat == nil {
		return "0"
	}
	text := d.rat.FloatString(6)
	return strings.TrimRight(strings.TrimRight(text, "0"), ".")
}

// IsZero reports whether the exact value is zero or uninitialized.
func (d Decimal) IsZero() bool { return d.rat == nil || d.rat.Sign() == 0 }

// Rat returns a defensive copy of the exact rational value (0 when uninitialized).
func (d Decimal) Rat() *big.Rat {
	if d.rat == nil {
		return new(big.Rat)
	}
	return new(big.Rat).Set(d.rat)
}

func (d Decimal) add(other Decimal) Decimal {
	left, right := d.rat, other.rat
	if left == nil {
		left = new(big.Rat)
	}
	if right == nil {
		right = new(big.Rat)
	}
	return Decimal{rat: new(big.Rat).Add(left, right)}
}

func (d Decimal) mul(other Decimal) Decimal {
	left, right := d.rat, other.rat
	if left == nil {
		left = new(big.Rat)
	}
	if right == nil {
		right = new(big.Rat)
	}
	return Decimal{rat: new(big.Rat).Mul(left, right)}
}

func (d Decimal) div(other Decimal) (Decimal, error) {
	if other.IsZero() {
		return Decimal{}, domain.ErrZeroDenominator
	}
	left := d.rat
	if left == nil {
		left = new(big.Rat)
	}
	return Decimal{rat: new(big.Rat).Quo(left, other.rat)}, nil
}

func ratio(numerator, denominator Decimal) Decimal {
	value, err := numerator.div(denominator)
	if err != nil {
		return zero()
	}
	return value
}

// Interval is the result assigned to one ending event.
type Interval struct {
	EndingID  domain.FillID
	VehicleID domain.VehicleID
	StartedAt time.Time
	EndedAt   time.Time
	Distance  Decimal
	Volume    Decimal
	Spend     Decimal
	Currency  domain.Currency
	Economy   Decimal
	Gap       Gap
}

// Totals contains ratio-of-totals and currency-separated cost results.
type Totals struct {
	Distance           Decimal
	Volume             Decimal
	DistanceByCurrency map[string]Decimal
	VolumeByCurrency   map[string]Decimal
	Spend              map[string]Decimal
	Economy            Decimal
	PricePerVolume     map[string]Decimal
	CostPerDistance    map[string]Decimal
}

// SeriesPoint is one rolling-window result at an ending event.
type SeriesPoint struct {
	At        time.Time
	VehicleID domain.VehicleID
	Distance  Decimal
	Volume    Decimal
	Economy   Decimal
	Gap       Gap
}

// PeriodBucket aggregates valid intervals by configured period start.
type PeriodBucket struct {
	Start    time.Time
	Distance Decimal
	Volume   Decimal
	Spend    map[string]Decimal
	Economy  Decimal
}

// Result contains all recomputed interval and aggregate projections.
type Result struct {
	Intervals []Interval
	Totals    Totals
	Rolling   []SeriesPoint
	Periods   []PeriodBucket
}
