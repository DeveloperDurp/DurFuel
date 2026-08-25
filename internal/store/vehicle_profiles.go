package store

import (
	"time"

	"github.com/google/uuid"
)

// VehicleProfile is the owner-scoped vehicle configuration stored separately from fuel entries.
type VehicleProfile struct {
	UpdatedAt    time.Time
	CreatedAt    time.Time
	ArchivedAt   *time.Time
	Model        *string
	Make         *string
	ModelYear    *int
	DistanceUnit string
	Nickname     string
	FuelType     string
	Currency     string
	VolumeUnit   string
	EconomyUnit  string
	Timezone     string
	Mode         string
	RowVersion   int64
	UserID       uuid.UUID
	ID           uuid.UUID
}

// CalculationEpoch records a confirmed tracking-mode interval.
type CalculationEpoch struct {
	StartedAt time.Time
	EndedAt   *time.Time
	Mode      string
	ID        uuid.UUID
	VehicleID uuid.UUID
	UserID    uuid.UUID
}
