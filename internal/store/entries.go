package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// CreateEntry persists an owner-scoped fuel entry and any attached tags.
func (s *Store) CreateEntry(ctx context.Context, input EntryInput) (Entry, error) {
	var created Entry
	err := s.runInTx(ctx, func(txCtx context.Context, tx *Store) error {
		var createErr error
		created, createErr = tx.createEntryRow(txCtx, input)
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
	distance, volume, price, err := input.decimals()
	if err != nil {
		return Entry{}, err
	}
	row := s.db.QueryRow(ctx, createEntrySQL,
		input.ID, input.UserID, input.VehicleID,
		input.OccurredAt, input.FillStatus,
		input.VehicleMode, distance,
		input.DistanceUnit, volume,
		input.VolumeUnit, price,
		input.Currency, input.Notes, input.EpochID,
	)
	entry, err := scanEntryRow(row, false)
	return entry, mapError("create entry", err)
}

// GetEntry returns an entry only when it belongs to ownerID.
func (s *Store) GetEntry(ctx context.Context, ownerID, entryID uuid.UUID) (Entry, error) {
	row := s.db.QueryRow(ctx, getEntrySQL, entryID, ownerID)
	entry, err := scanEntryRow(row, true)
	return entry, mapError("get entry", err)
}

// ListEntries returns owner-scoped entries in stable descending cursor order.
func (s *Store) ListEntries(
	ctx context.Context, ownerID, vehicleID uuid.UUID, cursor *Cursor, limit int32,
) ([]Entry, error) {
	return s.ListFilteredEntries(ctx, ownerID, vehicleID, EntryFilter{}, cursor, limit)
}

// ListEntriesByTag returns owner-scoped entries filtered case-insensitively by tag name.
func (s *Store) ListEntriesByTag(
	ctx context.Context, ownerID, vehicleID uuid.UUID, tag string, cursor *Cursor, limit int32,
) ([]Entry, error) {
	return s.ListFilteredEntries(ctx, ownerID, vehicleID, EntryFilter{Tag: strings.TrimSpace(tag)}, cursor, limit)
}

// EntryFilter narrows fuel history before cursor pagination.
type EntryFilter struct{ Tag, Status, Mode string }

// ListFilteredEntries applies all selected filters before limiting the result.
func (s *Store) ListFilteredEntries(ctx context.Context, ownerID, vehicleID uuid.UUID,
	filter EntryFilter, cursor *Cursor, limit int32,
) ([]Entry, error) {
	var after Cursor
	if cursor != nil {
		after = *cursor
	}
	rows, err := s.db.Query(ctx, listEntriesSQL, ownerID, vehicleID, after.OccurredAt, after.ID,
		filter.Tag, filter.Status, filter.Mode, limit)
	if err != nil {
		return nil, mapError("list entries", err)
	}
	entries, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Entry, error) {
		return scanEntryRow(row, true)
	})
	return entries, mapError("list entries", err)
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
	rows, err := s.db.Query(ctx, listStatsInputsSQL, ownerID, vehicleID, from, until)
	if err != nil {
		return nil, mapError("list stats inputs", err)
	}
	result, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (StatsInput, error) {
		item := StatsInput{VehicleID: vehicleID}
		scanErr := item.scan(row, nil)
		return item, scanErr
	})
	return result, mapError("list stats inputs", err)
}

func (item *StatsInput) scan(row rowScanner, vehicleID *uuid.UUID) error {
	fields := []any{
		&item.ID, &item.EpochID, &item.OccurredAt, &item.FillStatus, &item.VehicleMode,
		&item.DistanceInput, &item.DistanceUnit, &item.Volume, &item.VolumeUnit, &item.UnitPrice, &item.Currency,
		vehicleID,
	}
	if vehicleID == nil {
		fields = fields[:len(fields)-1]
	}
	return row.Scan(fields...)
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
	result, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (DashboardEntry, error) {
		var item DashboardEntry
		scanErr := item.scan(row, &item.VehicleID)
		item.StatsInput.VehicleID = item.VehicleID
		return item, scanErr
	})
	return result, mapError("list active vehicle entries", err)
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
		var entry ExportEntry
		if scanErr := rows.Scan(
			&entry.ID, &entry.VehicleID, &entry.VehicleName, &entry.OccurredAt,
			&entry.FillStatus, &entry.VehicleMode, &entry.DistanceInput, &entry.DistanceUnit,
			&entry.Volume, &entry.VolumeUnit, &entry.UnitPrice, &entry.Currency, &entry.Notes, &entry.Tags,
		); scanErr != nil {
			return fmt.Errorf("stream export entries: scan row: %w", scanErr)
		}
		if sinkErr := sink(entry); sinkErr != nil {
			return fmt.Errorf("stream export entries: sink row: %w", sinkErr)
		}
	}
	if rowsErr := rows.Err(); rowsErr != nil {
		return fmt.Errorf("stream export entries: rows: %w", rowsErr)
	}
	return nil
}

func (input EntryInput) decimals() (distance, volume, price pgtype.Numeric, err error) {
	if distance, err = numericValue(input.DistanceInput); err != nil {
		return
	}
	if volume, err = numericValue(input.Volume); err != nil {
		return
	}
	price, err = numericValue(input.UnitPrice)
	return
}

const statsColumnsSQL = `e.id, e.epoch_id, e.occurred_at, e.fill_status, e.vehicle_mode,
       e.distance_input::text, e.distance_unit, e.volume::text, e.volume_unit, e.unit_price::text, e.currency`

const listStatsInputsSQL = `
(SELECT ` + statsColumnsSQL + `
 FROM fuel_entries AS e
 WHERE e.user_id=$1 AND e.vehicle_id=$2 AND e.occurred_at < $3
 ORDER BY e.occurred_at DESC, e.id DESC LIMIT 1000)
UNION ALL
SELECT ` + statsColumnsSQL + `
FROM fuel_entries AS e
WHERE e.user_id=$1 AND e.vehicle_id=$2 AND e.occurred_at >= $3 AND e.occurred_at < $4
ORDER BY occurred_at ASC, id ASC`

const listActiveVehicleEntriesSQL = `
SELECT ` + statsColumnsSQL + `, e.vehicle_id
FROM vehicles AS v
JOIN fuel_entries AS e ON e.vehicle_id = v.id AND e.user_id = v.user_id
WHERE v.user_id = $1 AND v.archived_at IS NULL
ORDER BY e.vehicle_id ASC, e.occurred_at ASC, e.id ASC`

const streamExportEntriesSQL = `
SELECT fe.id, fe.vehicle_id, v.name AS vehicle_name, fe.occurred_at,
       fe.fill_status, fe.vehicle_mode, fe.distance_input::text,
       fe.distance_unit, fe.volume::text, fe.volume_unit,
       fe.unit_price::text, COALESCE(fe.currency, v.currency) AS currency, fe.notes,
       ` + entryTagsAggSQL + `
FROM fuel_entries AS fe
JOIN vehicles AS v ON v.id = fe.vehicle_id AND v.user_id = fe.user_id
WHERE fe.user_id = $1 AND fe.vehicle_id = $2
  AND fe.occurred_at >= $3 AND fe.occurred_at < $4
ORDER BY fe.occurred_at ASC, fe.id ASC`

const entryColumnsSQL = `fe.id,fe.user_id,fe.vehicle_id,fe.occurred_at,fe.fill_status,fe.vehicle_mode,
       fe.distance_input::text,fe.distance_unit,fe.volume::text,fe.volume_unit,
       fe.unit_price::text,fe.currency,fe.notes,fe.created_at,fe.updated_at,fe.row_version`

const createEntrySQL = `
INSERT INTO fuel_entries AS fe
(id,user_id,vehicle_id,occurred_at,fill_status,vehicle_mode,distance_input,distance_unit,
 volume,volume_unit,unit_price,currency,notes,epoch_id)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,NULLIF($14::uuid,'00000000-0000-0000-0000-000000000000'::uuid))
RETURNING ` + entryColumnsSQL

const entryTagsAggSQL = `COALESCE(
    (
        SELECT array_agg(t.name ORDER BY lower(t.name) ASC, t.id ASC)
        FROM fuel_entry_tags AS fet
        JOIN tags AS t ON t.id = fet.tag_id AND t.user_id = fe.user_id
        WHERE fet.fuel_entry_id = fe.id
    ),
    ARRAY[]::text[]
) AS tags`

const selectEntriesSQL = `SELECT ` + entryColumnsSQL + `, ` + entryTagsAggSQL + ` FROM fuel_entries AS fe`

const getEntrySQL = selectEntriesSQL + ` WHERE fe.id = $1 AND fe.user_id = $2`

const listEntriesSQL = selectEntriesSQL + `
WHERE fe.user_id = $1 AND fe.vehicle_id = $2
  AND ($3::timestamptz = '0001-01-01 00:00:00+00'::timestamptz OR (fe.occurred_at,fe.id) < ($3,$4::uuid))
  AND ($6::text = '' OR fe.fill_status = $6)
  AND ($7::text = '' OR fe.vehicle_mode = $7)
  AND ($5::text = '' OR EXISTS (
    SELECT 1
    FROM fuel_entry_tags AS fet
    JOIN tags AS t ON t.id = fet.tag_id AND t.user_id = fe.user_id
    WHERE fet.fuel_entry_id = fe.id AND lower(t.name) = lower($5::text)
  ))
ORDER BY fe.occurred_at DESC,fe.id DESC
LIMIT $8`
