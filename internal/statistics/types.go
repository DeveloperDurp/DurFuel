// Package statistics provides owner-scoped vehicle reports from authoritative fuel history.
package statistics

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"gitlab.com/fueltracker/fueltracker/internal/store"
)

// ErrInvalidRange identifies a missing or inverted half-open report range.
var ErrInvalidRange = errors.New("statistics: invalid date range")

// CalculationMode selects the authoritative distance calculation.
type CalculationMode string

const (
	// ModeOdometer calculates distance from odometer readings.
	ModeOdometer CalculationMode = "odometer"
	// ModeTrip calculates distance from trip-distance readings.
	ModeTrip CalculationMode = "trip"
)

// Repository provides bounded owner-scoped history retrieval.
type Repository interface {
	ListStatsInputs(context.Context, uuid.UUID, uuid.UUID, time.Time, time.Time) ([]store.StatsInput, error)
}

// Request defines one owner-scoped report range and display preference.
type Request struct { //nolint:govet // request fields stay grouped by query, timezone, and display concerns.
	From          time.Time
	Until         time.Time
	OwnerID       uuid.UUID
	VehicleID     uuid.UUID
	Mode          CalculationMode
	DistanceUnit  string
	VolumeUnit    string
	EconomyUnit   string
	RollingWindow time.Duration
	Location      *time.Location
}

// Summary contains ratio-of-totals and currency-separated measures.
type Summary struct { //nolint:govet // summary fields stay grouped for stable report serialization.
	Spend          map[string]CurrencySummary `json:"spend"`
	FuelUpCount    int                        `json:"fuel_up_count"`
	AverageEconomy string                     `json:"average_economy"`
	LastEconomy    string                     `json:"last_economy"`
	BestEconomy    string                     `json:"best_economy"`
	Distance       string                     `json:"distance"`
	Fuel           string                     `json:"fuel"`
}

// CurrencySummary contains measures that must not cross currencies.
type CurrencySummary struct {
	Spend           string `json:"spend"`
	AveragePrice    string `json:"average_price"`
	CostPerDistance string `json:"cost_per_distance"`
}

// Point is the shared source row for chart and accessible-table projections.
type Point struct {
	At       time.Time `json:"at"`
	Label    string    `json:"label"`
	Value    string    `json:"value"`
	Distance string    `json:"distance"`
	Fuel     string    `json:"fuel"`
	Gap      string    `json:"gap,omitempty"`
}

// ChartSeries contains report points for visual consumers.
type ChartSeries struct {
	Points []Point `json:"points"`
}

// AccessibleTable contains the same points for non-visual consumers.
type AccessibleTable struct {
	Rows []Point `json:"rows"`
}

// MonthBucket aggregates valid intervals by ending-full local month.
type MonthBucket struct {
	Spend         map[string]string `json:"spend"`
	Label         string            `json:"label"`
	Distance      string            `json:"distance"`
	Fuel          string            `json:"fuel"`
	Economy       string            `json:"economy"`
	CrossesPeriod bool              `json:"crosses_period"`
}

// Report contains all summary and series projections for one request.
type Report struct {
	Summary  Summary         `json:"summary"`
	Chart    ChartSeries     `json:"chart"`
	Table    AccessibleTable `json:"table"`
	Rolling  []Point         `json:"rolling"`
	Months   []MonthBucket   `json:"months"`
	Odometer []Point         `json:"odometer"`
	Gaps     []string        `json:"gaps"`
}
