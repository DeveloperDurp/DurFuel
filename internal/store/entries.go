package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"gitlab.com/fueltracker/fueltracker/internal/store/gen"
)

// CreateEntry persists an owner-scoped fuel entry.
func (s *Store) CreateEntry(ctx context.Context, input EntryInput) (Entry, error) {
	if input.EpochID != uuid.Nil {
		return s.createEntryInEpoch(ctx, input)
	}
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
	row, err := s.q.CreateEntry(ctx, gen.CreateEntryParams{
		ID: input.ID, UserID: input.UserID, VehicleID: input.VehicleID,
		OccurredAt: input.OccurredAt, FillStatus: input.FillStatus,
		VehicleMode: input.VehicleMode, DistanceInput: distance,
		DistanceUnit: input.DistanceUnit, Volume: volume,
		VolumeUnit: input.VolumeUnit, UnitPrice: price,
		Currency: input.Currency, Notes: input.Notes,
	})
	if err != nil {
		return Entry{}, mapError("create entry", err)
	}
	return entryFromCreated(row), nil
}

// GetEntry returns an entry only when it belongs to ownerID.
func (s *Store) GetEntry(ctx context.Context, ownerID, entryID uuid.UUID) (Entry, error) {
	row, err := s.q.GetEntry(ctx, gen.GetEntryParams{ID: entryID, UserID: ownerID})
	if err != nil {
		return Entry{}, mapError("get entry", err)
	}
	return entryFromRow(row), nil
}

// ListEntries returns owner-scoped entries in stable descending cursor order.
func (s *Store) ListEntries(
	ctx context.Context, ownerID, vehicleID uuid.UUID, cursor *Cursor, limit int32,
) ([]Entry, error) {
	occurredAt, id := time.Time{}, uuid.Nil
	if cursor != nil {
		occurredAt, id = cursor.OccurredAt, cursor.ID
	}
	rows, err := s.q.ListEntries(ctx, gen.ListEntriesParams{
		UserID: ownerID, VehicleID: vehicleID, Column3: occurredAt,
		Column4: id, Limit: limit,
	})
	if err != nil {
		return nil, mapError("list entries", err)
	}
	entries := make([]Entry, 0, len(rows))
	for _, row := range rows {
		entries = append(entries, entryFromListRow(row))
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

// DeleteEntry removes an owner-scoped entry when version matches.
func (s *Store) DeleteEntry(ctx context.Context, ownerID, vehicleID, entryID uuid.UUID, version int64) error {
	rows, err := s.q.DeleteEntry(ctx, gen.DeleteEntryParams{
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
}

// StatsInput contains authoritative fields needed by statistics calculations.
type StatsInput struct {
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
			ID: row.ID, EpochID: epochID, OccurredAt: row.OccurredAt, FillStatus: row.FillStatus,
			VehicleMode: row.VehicleMode, DistanceInput: stringPtr(valueText(row.DistanceInput)),
			DistanceUnit: row.DistanceUnit, Volume: stringPtr(valueText(row.Volume)),
			VolumeUnit: row.VolumeUnit, UnitPrice: stringPtr(valueText(row.UnitPrice)),
			Currency: row.Currency,
		})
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
			&volume, &entry.VolumeUnit, &unitPrice, &entry.Currency, &entry.Notes,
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

const streamExportEntriesSQL = `
SELECT e.id, e.vehicle_id, v.name AS vehicle_name, e.occurred_at,
       e.fill_status, e.vehicle_mode, e.distance_input::text,
       e.distance_unit, e.volume::text, e.volume_unit,
       e.unit_price::text, e.currency, e.notes
FROM fuel_entries AS e
JOIN vehicles AS v ON v.id = e.vehicle_id AND v.user_id = e.user_id
WHERE e.user_id = $1 AND e.vehicle_id = $2
  AND e.occurred_at >= $3 AND e.occurred_at < $4
ORDER BY e.occurred_at ASC, e.id ASC`

func entryFromCreated(row gen.CreateEntryRow) Entry {
	return Entry{
		ID: row.ID, UserID: row.UserID, VehicleID: row.VehicleID,
		OccurredAt: row.OccurredAt, FillStatus: row.FillStatus,
		VehicleMode: row.VehicleMode, DistanceInput: stringPtr(row.DistanceInput),
		DistanceUnit: row.DistanceUnit, Volume: stringPtr(row.Volume),
		VolumeUnit: row.VolumeUnit, UnitPrice: stringPtr(row.UnitPrice),
		Currency: row.Currency, Notes: row.Notes, CreatedAt: row.CreatedAt,
		UpdatedAt: row.UpdatedAt, RowVersion: row.RowVersion,
	}
}

func entryFromRow(row gen.GetEntryRow) Entry {
	return Entry{
		ID: row.ID, UserID: row.UserID, VehicleID: row.VehicleID,
		OccurredAt: row.OccurredAt, FillStatus: row.FillStatus,
		VehicleMode: row.VehicleMode, DistanceInput: stringPtr(row.DistanceInput),
		DistanceUnit: row.DistanceUnit, Volume: stringPtr(row.Volume),
		VolumeUnit: row.VolumeUnit, UnitPrice: stringPtr(row.UnitPrice),
		Currency: row.Currency, Notes: row.Notes, CreatedAt: row.CreatedAt,
		UpdatedAt: row.UpdatedAt, RowVersion: row.RowVersion,
	}
}

func entryFromListRow(row gen.ListEntriesRow) Entry {
	return Entry{
		ID: row.ID, UserID: row.UserID, VehicleID: row.VehicleID,
		OccurredAt: row.OccurredAt, FillStatus: row.FillStatus,
		VehicleMode: row.VehicleMode, DistanceInput: stringPtr(row.DistanceInput),
		DistanceUnit: row.DistanceUnit, Volume: stringPtr(row.Volume),
		VolumeUnit: row.VolumeUnit, UnitPrice: stringPtr(row.UnitPrice),
		Currency: row.Currency, Notes: row.Notes, CreatedAt: row.CreatedAt,
		UpdatedAt: row.UpdatedAt, RowVersion: row.RowVersion,
	}
}
func stringPtr(value string) *string { return &value }

func valueText(value interface{}) string { return fmt.Sprint(value) }
