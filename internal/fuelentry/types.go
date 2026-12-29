package fuelentry

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"gitlab.com/fueltracker/fueltracker/internal/fuelcalc"
	"gitlab.com/fueltracker/fueltracker/internal/store"
)

var (
	// ErrDuplicateConfirmationRequired requires explicit confirmation of an advisory duplicate.
	ErrDuplicateConfirmationRequired = errors.New("fuel entry: duplicate confirmation required")
	// ErrChronology identifies a reading that would move the odometer backward.
	ErrChronology = errors.New("fuel entry: chronology invalid")
	// ErrEpochMismatch identifies a mutation against an inactive calculation epoch.
	ErrEpochMismatch = errors.New("fuel entry: calculation epoch mismatch")
	// ErrMissedVolume identifies a missed marker carrying purchase volume.
	ErrMissedVolume = errors.New("fuel entry: missed marker cannot have volume")
	// ErrZeroVolume identifies a missing or zero purchase volume.
	ErrZeroVolume = errors.New("fuel entry: volume must be positive")
	// ErrPriceCurrencyPair identifies a unit price provided without a currency or vice versa.
	ErrPriceCurrencyPair = errors.New("fuel entry: unit price and currency must both be provided")
	// ErrInvalidInput identifies a malformed fuel-entry measurement, price, or currency.
	ErrInvalidInput = errors.New("fuel entry: invalid input")
)

// Input contains authoritative fuel-entry write fields.
type Input struct {
	OccurredAt       time.Time
	Distance         string
	DistanceUnit     string
	Volume           string
	VolumeUnit       string
	UnitPrice        string
	Currency         string
	Notes            string
	FillStatus       string
	VehicleMode      string
	Tags             []string
	EpochID          uuid.UUID
	ConfirmDuplicate bool
	Rollover         bool
}

// Entry is a persisted fuel entry with mutation impact metadata.
type Entry struct {
	Impact Impact
	store.Entry
}

// Impact describes intervals and aggregates affected by a mutation.
type Impact struct {
	Until               time.Time
	Result              *fuelcalc.Result
	AffectedIntervalIDs []uuid.UUID
}

// Page is a cursor-paginated fuel-entry result.
type Page struct {
	NextCursor *store.Cursor
	Entries    []Entry
}

// Repository defines the owner-scoped persistence seam used by Service.
type Repository interface {
	DuplicateExists(context.Context, uuid.UUID, uuid.UUID, time.Time) (bool, error)
	CreateEntryTransactional(context.Context, store.EntryInput) (store.Entry, error)
	GetEntry(context.Context, uuid.UUID, uuid.UUID) (store.Entry, error)
	ListEntriesByTag(context.Context, uuid.UUID, uuid.UUID, string, *store.Cursor, int32) ([]store.Entry, error)
	ListUserTags(context.Context, uuid.UUID) ([]store.Tag, error)
	ListVehicleTags(context.Context, uuid.UUID, uuid.UUID) ([]store.Tag, error)
	GetVehicleEntryContext(context.Context, uuid.UUID, uuid.UUID) (store.EntryContext, error)
	GetEntryEpoch(context.Context, uuid.UUID, uuid.UUID) (uuid.UUID, error)
	CreateEntryRolloverTransactional(context.Context, store.EntryInput, string, time.Time) (store.Entry, error)
	UpdateEntryTransactional(context.Context, store.EntryInput, int64) (store.Entry, error)
	DeleteEntryTransactional(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, int64) (store.Entry, error)
	ListStatsInputs(context.Context, uuid.UUID, uuid.UUID, time.Time, time.Time) ([]store.StatsInput, error)
}
