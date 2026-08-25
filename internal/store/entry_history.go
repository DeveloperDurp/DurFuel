package store

import (
	"context"
	"time"

	"github.com/google/uuid"
)

const createEntryInEpochSQL = `
INSERT INTO fuel_entries
(id,user_id,vehicle_id,epoch_id,occurred_at,fill_status,vehicle_mode,
 distance_input,distance_unit,volume,volume_unit,unit_price,currency,notes)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)
RETURNING id,user_id,vehicle_id,occurred_at,fill_status,vehicle_mode,
 distance_input::text,distance_unit,volume::text,volume_unit,
 unit_price::text,currency,notes,created_at,updated_at,row_version`

const activeEntryContextSQL = `
SELECT v.mode, e.id
FROM vehicles AS v
LEFT JOIN LATERAL (
 SELECT id FROM vehicle_calculation_epochs
 WHERE vehicle_id=v.id AND user_id=v.user_id AND ended_at IS NULL
 ORDER BY started_at DESC LIMIT 1
) AS e ON true
WHERE v.id=$1 AND v.user_id=$2`

const updateEntryAndGetSQL = `
UPDATE fuel_entries SET occurred_at=$4, fill_status=$5, vehicle_mode=$6,
 distance_input=$7, distance_unit=$8, volume=$9, volume_unit=$10,
 unit_price=$11, currency=$12, notes=$13,
 epoch_id=COALESCE(NULLIF($14::uuid,
 '00000000-0000-0000-0000-000000000000'::uuid), epoch_id),
 row_version=row_version+1, updated_at=now()
WHERE id=$1 AND user_id=$2 AND vehicle_id=$3 AND row_version=$15
RETURNING id,user_id,vehicle_id,occurred_at,fill_status,vehicle_mode,
 distance_input::text,distance_unit,volume::text,volume_unit,
 unit_price::text,currency,notes,created_at,updated_at,row_version`

const deleteEntryAndGetSQL = `
DELETE FROM fuel_entries
WHERE id=$1 AND user_id=$2 AND vehicle_id=$3 AND row_version=$4
RETURNING id,user_id,vehicle_id,occurred_at,fill_status,vehicle_mode,
 distance_input::text,distance_unit,volume::text,volume_unit,
 unit_price::text,currency,notes,created_at,updated_at,row_version`

func (s *Store) createEntryInEpoch(ctx context.Context, input EntryInput) (Entry, error) {
	distance, err := numericValue(input.DistanceInput)
	if err != nil {
		return Entry{}, err
	}
	volume, err := numericValue(input.Volume)
	if err != nil {
		return Entry{}, err
	}
	price, err := numericValue(input.UnitPrice)
	if err != nil {
		return Entry{}, err
	}
	row := s.db.QueryRow(ctx, createEntryInEpochSQL,
		input.ID, input.UserID, input.VehicleID, input.EpochID, input.OccurredAt,
		input.FillStatus, input.VehicleMode, distance, input.DistanceUnit, volume,
		input.VolumeUnit, price, input.Currency, input.Notes,
	)
	return scanEntry(row, "create entry")
}

// GetVehicleEntryContext returns the active owner-scoped vehicle epoch.
func (s *Store) GetVehicleEntryContext(ctx context.Context, ownerID, vehicleID uuid.UUID) (EntryContext, error) {
	var entryContext EntryContext
	err := s.db.QueryRow(ctx, activeEntryContextSQL, vehicleID, ownerID).
		Scan(&entryContext.Mode, &entryContext.EpochID)
	return entryContext, mapError("get entry context", err)
}

// GetEntryEpoch returns the epoch attached to an owner-scoped entry.
func (s *Store) GetEntryEpoch(ctx context.Context, ownerID, entryID uuid.UUID) (uuid.UUID, error) {
	var epochID uuid.UUID
	err := s.db.QueryRow(ctx,
		`SELECT epoch_id FROM fuel_entries WHERE id=$1 AND user_id=$2`, entryID, ownerID,
	).Scan(&epochID)
	return epochID, mapError("get entry epoch", err)
}

// DuplicateExists reports an exact-time entry advisory.
func (s *Store) DuplicateExists(ctx context.Context, ownerID, vehicleID uuid.UUID, occurredAt time.Time) (bool, error) {
	var exists bool
	err := s.db.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM fuel_entries WHERE user_id=$1 AND vehicle_id=$2 AND occurred_at=$3)`,
		ownerID, vehicleID, occurredAt,
	).Scan(&exists)
	return exists, mapError("check duplicate entry", err)
}

// UpdateEntryAndGet updates all entry fields under a row-version precondition.
func (s *Store) UpdateEntryAndGet(ctx context.Context, input EntryInput, version int64) (Entry, error) {
	distance, err := numericValue(input.DistanceInput)
	if err != nil {
		return Entry{}, err
	}
	volume, err := numericValue(input.Volume)
	if err != nil {
		return Entry{}, err
	}
	price, err := numericValue(input.UnitPrice)
	if err != nil {
		return Entry{}, err
	}
	row := s.db.QueryRow(ctx, updateEntryAndGetSQL,
		input.ID, input.UserID, input.VehicleID, input.OccurredAt, input.FillStatus,
		input.VehicleMode, distance, input.DistanceUnit, volume, input.VolumeUnit,
		price, input.Currency, input.Notes, input.EpochID, version,
	)
	return scanEntry(row, "update entry")
}

// DeleteEntryAndGet deletes an entry and returns its deleted row.
func (s *Store) DeleteEntryAndGet(
	ctx context.Context, ownerID, vehicleID, entryID uuid.UUID, version int64,
) (Entry, error) {
	row := s.db.QueryRow(ctx, deleteEntryAndGetSQL,
		entryID, ownerID, vehicleID, version,
	)
	return scanEntry(row, "delete entry")
}

func scanEntry(row rowScanner, operation string) (Entry, error) {
	var entry Entry
	var distance, volume, price string
	err := row.Scan(
		&entry.ID, &entry.UserID, &entry.VehicleID, &entry.OccurredAt,
		&entry.FillStatus, &entry.VehicleMode, &distance, &entry.DistanceUnit,
		&volume, &entry.VolumeUnit, &price, &entry.Currency, &entry.Notes,
		&entry.CreatedAt, &entry.UpdatedAt, &entry.RowVersion,
	)
	if err != nil {
		return Entry{}, mapError(operation, err)
	}
	entry.DistanceInput, entry.Volume, entry.UnitPrice = &distance, &volume, &price
	return entry, nil
}
