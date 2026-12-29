package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"gitlab.com/fueltracker/fueltracker/internal/store/gen"
)

// CreateEntry persists an owner-scoped fuel entry and any attached tags.
func (s *Store) CreateEntry(ctx context.Context, input EntryInput) (Entry, error) {
	var created Entry
	err := s.runInTx(ctx, func(txCtx context.Context, tx *Store) error {
		var createErr error
		if input.EpochID != uuid.Nil {
			created, createErr = tx.createEntryInEpoch(txCtx, input)
		} else {
			created, createErr = tx.createEntryRow(txCtx, input)
		}
		if createErr != nil {
			return createErr
		}
		if len(input.Tags) == 0 {
			return nil
		}
		tags, tagErr := tx.ReplaceEntryTags(txCtx, input.UserID, created.ID, input.Tags)
		if tagErr != nil {
			return tagErr
		}
		created.Tags = tags
		return nil
	})
	return created, err
}

func (s *Store) createEntryRow(ctx context.Context, input EntryInput) (Entry, error) {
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
	row := s.db.QueryRow(ctx, createEntrySQL,
		input.ID, input.UserID, input.VehicleID,
		input.OccurredAt, input.FillStatus,
		input.VehicleMode, distance,
		input.DistanceUnit, volume,
		input.VolumeUnit, price,
		input.Currency, input.Notes,
	)
	return scanEntry(row, "create entry")
}

// GetEntry returns an entry only when it belongs to ownerID.
func (s *Store) GetEntry(ctx context.Context, ownerID, entryID uuid.UUID) (Entry, error) {
	row := s.db.QueryRow(ctx, getEntrySQL, entryID, ownerID)
	return scanEntryWithTags(row, "get entry")
}

// ListEntries returns owner-scoped entries in stable descending cursor order.
func (s *Store) ListEntries(
	ctx context.Context, ownerID, vehicleID uuid.UUID, cursor *Cursor, limit int32,
) ([]Entry, error) {
	occurredAt, id := time.Time{}, uuid.Nil
	if cursor != nil {
		occurredAt, id = cursor.OccurredAt, cursor.ID
	}
	rows, err := s.db.Query(ctx, listEntriesSQL, ownerID, vehicleID, occurredAt, id, limit)
	if err != nil {
		return nil, mapError("list entries", err)
	}
	defer rows.Close()
	entries := make([]Entry, 0)
	for rows.Next() {
		entry, scanErr := scanEntryWithTags(rows, "list entries")
		if scanErr != nil {
			return nil, scanErr
		}
		entries = append(entries, entry)
	}
	if rowsErr := rows.Err(); rowsErr != nil {
		return nil, mapError("list entries", rowsErr)
	}
	return entries, nil
}

// ListEntriesByTag returns owner-scoped entries filtered case-insensitively by tag name.
func (s *Store) ListEntriesByTag(
	ctx context.Context, ownerID, vehicleID uuid.UUID, tag string, cursor *Cursor, limit int32,
) ([]Entry, error) {
	trimmed := strings.TrimSpace(tag)
	if trimmed == "" {
		return s.ListEntries(ctx, ownerID, vehicleID, cursor, limit)
	}
	occurredAt, id := time.Time{}, uuid.Nil
	if cursor != nil {
		occurredAt, id = cursor.OccurredAt, cursor.ID
	}
	rows, err := s.db.Query(ctx, listEntriesByTagSQL, ownerID, vehicleID, occurredAt, id, trimmed, limit)
	if err != nil {
		return nil, mapError("list entries by tag", err)
	}
	defer rows.Close()
	entries := make([]Entry, 0)
	for rows.Next() {
		entry, scanErr := scanEntryWithTags(rows, "list entries by tag")
		if scanErr != nil {
			return nil, scanErr
		}
		entries = append(entries, entry)
	}
	if rowsErr := rows.Err(); rowsErr != nil {
		return nil, mapError("list entries by tag", rowsErr)
	}
	return entries, nil
}

// UpdateEntry changes an owner-scoped entry when version matches.
func (s *Store) UpdateEntry(ctx context.Context, input EntryInput, version int64) error {
	rows, err := s.q.UpdateEntry(ctx, gen.UpdateEntryParams{
		ID: input.ID, UserID: input.UserID, VehicleID: input.VehicleID,
		OccurredAt: input.OccurredAt, Notes: input.Notes, RowVersion: version,
	})
	if err != nil {
		return mapError("update entry", err)
	}
	if rows == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteEntry removes an owner-scoped entry and detaches its tags when version matches.
func (s *Store) DeleteEntry(ctx context.Context, ownerID, vehicleID, entryID uuid.UUID, version int64) error {
	return s.runInTx(ctx, func(txCtx context.Context, tx *Store) error {
		if lockErr := tx.lockEntryForDelete(txCtx, ownerID, vehicleID, entryID, version); lockErr != nil {
			return lockErr
		}
		if detachErr := tx.DetachEntryTags(txCtx, ownerID, entryID); detachErr != nil {
			return detachErr
		}
		rows, err := tx.q.DeleteEntry(txCtx, gen.DeleteEntryParams{
			ID: entryID, UserID: ownerID, VehicleID: vehicleID,
			RowVersion: version,
		})
		if err != nil {
			return mapError("delete entry", err)
		}
		if rows == 0 {
			return ErrNotFound
		}
		return nil
	})
}

// StatsInput contains authoritative fields needed by statistics calculations.
type StatsInput struct {
	VehicleID     uuid.UUID
	OccurredAt    time.Time
	DistanceInput *string
	DistanceUnit  *string
	Volume        *string
	VolumeUnit    *string
	UnitPrice     *string
	Currency      *string
	FillStatus    string
	VehicleMode   string
	ID            uuid.UUID
	EpochID       uuid.UUID
}

// ListStatsInputs returns owner-scoped source entries for a time range.
func (s *Store) ListStatsInputs(
	ctx context.Context, ownerID, vehicleID uuid.UUID, from, until time.Time,
) ([]StatsInput, error) {
	rows, err := s.q.ListStatsInputs(ctx, gen.ListStatsInputsParams{
		UserID: ownerID, VehicleID: vehicleID, OccurredAt: from,
		OccurredAt_2: until,
	})
	if err != nil {
		return nil, mapError("list stats inputs", err)
	}
	result := make([]StatsInput, 0, len(rows))
	for _, row := range rows {
		var epochID uuid.UUID
		if row.EpochID.Valid {
			epochID = uuid.UUID(row.EpochID.Bytes)
		}
		result = append(result, StatsInput{
			ID: row.ID, VehicleID: vehicleID, EpochID: epochID, OccurredAt: row.OccurredAt, FillStatus: row.FillStatus,
			VehicleMode: row.VehicleMode, DistanceInput: stringPtr(valueText(row.DistanceInput)),
			DistanceUnit: row.DistanceUnit, Volume: stringPtr(valueText(row.Volume)),
			VolumeUnit: row.VolumeUnit, UnitPrice: stringPtr(valueText(row.UnitPrice)),
			Currency: row.Currency,
		})
	}
	return result, nil
}

// DashboardEntry pairs owner-scoped StatsInput with its VehicleID for batched dashboard queries.
type DashboardEntry struct {
	StatsInput
	VehicleID uuid.UUID
}

// ListActiveVehicleEntries fetches all fuel entries for the owner's active vehicles in one query.
func (s *Store) ListActiveVehicleEntries(
	ctx context.Context, ownerID uuid.UUID,
) ([]DashboardEntry, error) {
	rows, err := s.db.Query(ctx, listActiveVehicleEntriesSQL, ownerID)
	if err != nil {
		return nil, mapError("list active vehicle entries", err)
	}
	defer rows.Close()
	result := make([]DashboardEntry, 0)
	for rows.Next() {
		var (
			item    DashboardEntry
			epochID pgtype.UUID
		)
		if scanErr := rows.Scan(
			&item.ID, &item.VehicleID, &epochID, &item.OccurredAt,
			&item.FillStatus, &item.VehicleMode, &item.DistanceInput, &item.DistanceUnit,
			&item.Volume, &item.VolumeUnit, &item.UnitPrice, &item.Currency,
		); scanErr != nil {
			return nil, mapError("list active vehicle entries", scanErr)
		}
		if epochID.Valid {
			item.EpochID = uuid.UUID(epochID.Bytes)
		}
		item.StatsInput.VehicleID = item.VehicleID
		result = append(result, item)
	}
	if rowsErr := rows.Err(); rowsErr != nil {
		return nil, mapError("list active vehicle entries", rowsErr)
	}
	return result, nil
}

// StreamExportEntries invokes sink once per ordered export row without materializing the result set.
func (s *Store) StreamExportEntries(ctx context.Context, query ExportQuery, sink func(ExportEntry) error) error {
	if sink == nil {
		return errors.New("stream export entries: nil sink")
	}
	rows, err := s.db.Query(ctx, streamExportEntriesSQL, query.OwnerID, query.VehicleID, query.From, query.Until)
	if err != nil {
		return mapError("stream export entries", err)
	}
	defer rows.Close()
	for rows.Next() {
		var (
			entry         ExportEntry
			distanceInput *string
			volume        *string
			unitPrice     *string
		)
		if scanErr := rows.Scan(
			&entry.ID, &entry.VehicleID, &entry.VehicleName, &entry.OccurredAt,
			&entry.FillStatus, &entry.VehicleMode, &distanceInput, &entry.DistanceUnit,
			&volume, &entry.VolumeUnit, &unitPrice, &entry.Currency, &entry.Notes, &entry.Tags,
		); scanErr != nil {
			return fmt.Errorf("stream export entries: scan row: %w", scanErr)
		}
		entry.DistanceInput, entry.Volume, entry.UnitPrice = distanceInput, volume, unitPrice
		if sinkErr := sink(entry); sinkErr != nil {
			return fmt.Errorf("stream export entries: sink row: %w", sinkErr)
		}
	}
	if rowsErr := rows.Err(); rowsErr != nil {
		return fmt.Errorf("stream export entries: rows: %w", rowsErr)
	}
	return nil
}

const listActiveVehicleEntriesSQL = `
SELECT e.id, e.vehicle_id, e.epoch_id, e.occurred_at,
       e.fill_status, e.vehicle_mode, e.distance_input::text, e.distance_unit,
       e.volume::text, e.volume_unit, e.unit_price::text, e.currency
FROM vehicles AS v
JOIN fuel_entries AS e ON e.vehicle_id = v.id AND e.user_id = v.user_id
WHERE v.user_id = $1 AND v.archived_at IS NULL
ORDER BY e.vehicle_id ASC, e.occurred_at ASC, e.id ASC`

const streamExportEntriesSQL = `
SELECT e.id, e.vehicle_id, v.name AS vehicle_name, e.occurred_at,
       e.fill_status, e.vehicle_mode, e.distance_input::text,
       e.distance_unit, e.volume::text, e.volume_unit,
       e.unit_price::text, COALESCE(e.currency, v.currency) AS currency, e.notes,
       COALESCE(
           (
               SELECT array_agg(t.name ORDER BY lower(t.name) ASC, t.id ASC)
               FROM fuel_entry_tags AS fet
               JOIN tags AS t ON t.id = fet.tag_id AND t.user_id = e.user_id
               WHERE fet.fuel_entry_id = e.id
           ),
           ARRAY[]::text[]
       ) AS tags
FROM fuel_entries AS e
JOIN vehicles AS v ON v.id = e.vehicle_id AND v.user_id = e.user_id
WHERE e.user_id = $1 AND e.vehicle_id = $2
  AND e.occurred_at >= $3 AND e.occurred_at < $4
ORDER BY e.occurred_at ASC, e.id ASC`

const createEntrySQL = `
INSERT INTO fuel_entries (id, user_id, vehicle_id, occurred_at, fill_status, vehicle_mode, distance_input, distance_unit, volume, volume_unit, unit_price, currency, notes)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)
RETURNING id,user_id,vehicle_id,occurred_at,fill_status,vehicle_mode,distance_input::text,distance_unit,volume::text,volume_unit,unit_price::text,currency,notes,created_at,updated_at,row_version`

const entryTagsAggSQL = `COALESCE(
    (
        SELECT array_agg(t.name ORDER BY lower(t.name) ASC, t.id ASC)
        FROM fuel_entry_tags AS fet
        JOIN tags AS t ON t.id = fet.tag_id AND t.user_id = fe.user_id
        WHERE fet.fuel_entry_id = fe.id
    ),
    ARRAY[]::text[]
) AS tags`

const getEntrySQL = `
SELECT fe.id,fe.user_id,fe.vehicle_id,fe.occurred_at,fe.fill_status,fe.vehicle_mode,
       fe.distance_input::text,fe.distance_unit,fe.volume::text,fe.volume_unit,
       fe.unit_price::text,fe.currency,fe.notes,fe.created_at,fe.updated_at,fe.row_version,
       ` + entryTagsAggSQL + `
FROM fuel_entries AS fe
WHERE fe.id = $1 AND fe.user_id = $2`

const listEntriesSQL = `
SELECT fe.id,fe.user_id,fe.vehicle_id,fe.occurred_at,fe.fill_status,fe.vehicle_mode,
       fe.distance_input::text,fe.distance_unit,fe.volume::text,fe.volume_unit,
       fe.unit_price::text,fe.currency,fe.notes,fe.created_at,fe.updated_at,fe.row_version,
       ` + entryTagsAggSQL + `
FROM fuel_entries AS fe
WHERE fe.user_id = $1 AND fe.vehicle_id = $2
  AND ($3::timestamptz = '0001-01-01 00:00:00+00'::timestamptz OR (fe.occurred_at,fe.id) < ($3,$4::uuid))
ORDER BY fe.occurred_at DESC,fe.id DESC
LIMIT $5`

const listEntriesByTagSQL = `
SELECT fe.id,fe.user_id,fe.vehicle_id,fe.occurred_at,fe.fill_status,fe.vehicle_mode,
       fe.distance_input::text,fe.distance_unit,fe.volume::text,fe.volume_unit,
       fe.unit_price::text,fe.currency,fe.notes,fe.created_at,fe.updated_at,fe.row_version,
       ` + entryTagsAggSQL + `
FROM fuel_entries AS fe
WHERE fe.user_id = $1 AND fe.vehicle_id = $2
  AND ($3::timestamptz = '0001-01-01 00:00:00+00'::timestamptz OR (fe.occurred_at,fe.id) < ($3,$4::uuid))
  AND EXISTS (
    SELECT 1
    FROM fuel_entry_tags AS fet
    JOIN tags AS t ON t.id = fet.tag_id AND t.user_id = fe.user_id
    WHERE fet.fuel_entry_id = fe.id AND lower(t.name) = lower($5::text)
  )
ORDER BY fe.occurred_at DESC,fe.id DESC
LIMIT $6`

func stringPtr(value string) *string { return &value }

func valueText(value interface{}) string { return fmt.Sprint(value) }
