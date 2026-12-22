// Package store provides ownership-scoped PostgreSQL persistence adapters.
package store

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"gitlab.com/fueltracker/fueltracker/internal/store/gen"
)

// Store exposes domain-facing persistence operations backed by PostgreSQL.
type Store struct {
	pool *pgxpool.Pool
	db   gen.DBTX
	q    gen.Querier
}

// New creates a store backed by pool.
func New(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool, db: pool, q: gen.New(pool)}
}

// Pool returns the underlying pool for lifecycle wiring.
func (s *Store) Pool() *pgxpool.Pool { return s.pool }

// InTransaction runs fn atomically with a store bound to the transaction.
func (s *Store) InTransaction(ctx context.Context, fn func(context.Context, *Store) error) error {
	return WithTx(ctx, s.pool, fn)
}

// User is the store representation of an account.
type User struct {
	CreatedAt    time.Time
	UpdatedAt    time.Time
	DisplayName  *string
	Email        string
	PasswordHash string
	RowVersion   int64
	ID           uuid.UUID
}

// Token is the store representation of a personal access token.
type Token struct {
	CreatedAt  time.Time
	ExpiresAt  *time.Time
	RevokedAt  *time.Time
	LastUsedAt *time.Time
	Name       string
	Hash       []byte
	RowVersion int64
	ID         uuid.UUID
	UserID     uuid.UUID
}

// Session is the store representation of a server-side session.
type Session struct {
	ExpiresAt  time.Time
	CreatedAt  time.Time
	LastSeenAt time.Time
	RevokedAt  *time.Time
	Hash       []byte
	RowVersion int64
	ID         uuid.UUID
	UserID     uuid.UUID
}

// Vehicle is the store representation of an owned vehicle.
type Vehicle struct {
	EpochStartedAt time.Time
	CreatedAt      time.Time
	UpdatedAt      time.Time
	ArchivedAt     *time.Time
	Name           string
	Mode           string
	RowVersion     int64
	ID             uuid.UUID
	UserID         uuid.UUID
}

// Tag is the store representation of an owned fuel-entry tag.
type Tag struct {
	CreatedAt  time.Time
	Name       string
	RowVersion int64
	ID         uuid.UUID
	UserID     uuid.UUID
}

// Entry is the store representation of an owned fuel entry.
type Entry struct {
	UpdatedAt     time.Time
	OccurredAt    time.Time
	CreatedAt     time.Time
	Currency      *string
	Notes         *string
	DistanceInput *string
	DistanceUnit  *string
	Volume        *string
	VolumeUnit    *string
	UnitPrice     *string
	Tags          []string
	VehicleMode   string
	FillStatus    string
	RowVersion    int64
	ID            uuid.UUID
	UserID        uuid.UUID
	VehicleID     uuid.UUID
}

// EntryInput contains the authoritative fields accepted for an entry write.
type EntryInput struct {
	OccurredAt    time.Time
	VolumeUnit    *string
	DistanceInput *string
	DistanceUnit  *string
	Volume        *string
	UnitPrice     *string
	Currency      *string
	Notes         *string
	Tags          []string
	VehicleMode   string
	FillStatus    string
	ID            uuid.UUID
	UserID        uuid.UUID
	VehicleID     uuid.UUID
	EpochID       uuid.UUID
}

// EntryContext identifies the vehicle tracking mode and active calculation epoch.
type EntryContext struct {
	Mode    string
	EpochID uuid.UUID
}

// ExportQuery identifies one owner-scoped deterministic export range.
type ExportQuery struct {
	From      time.Time
	Until     time.Time
	OwnerID   uuid.UUID
	VehicleID uuid.UUID
}

// ExportEntry is one persisted entry projected for CSV export.
type ExportEntry struct {
	OccurredAt    time.Time
	VehicleName   string
	DistanceInput *string
	DistanceUnit  *string
	Volume        *string
	VolumeUnit    *string
	UnitPrice     *string
	Currency      *string
	Notes         *string
	Tags          []string
	VehicleMode   string
	FillStatus    string
	VehicleID     uuid.UUID
	ID            uuid.UUID
}

// Cursor identifies the last row in a stable time-and-ID ordering.
type Cursor struct {
	OccurredAt time.Time
	ID         uuid.UUID
}
