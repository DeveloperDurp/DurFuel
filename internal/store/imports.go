package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"gitlab.com/fueltracker/fueltracker/internal/store/gen"
)

// ImportBatch is an owner-scoped import staging batch.
type ImportBatch struct {
	CreatedAt, ExpiresAt, CompletedAt *time.Time
	Filename, Status                  string
	RowVersion                        int64
	ID, UserID                        uuid.UUID
}

// ImportRow is a staged import record belonging to a batch.
type ImportRow struct {
	CreatedAt   time.Time
	ErrorDetail *string
	Status      string
	RawData     json.RawMessage
	RowNumber   int32
	ID          uuid.UUID
	BatchID     uuid.UUID
}

// CreateImportBatch persists an owner-scoped import batch.
func (s *Store) CreateImportBatch(ctx context.Context, batch ImportBatch) (ImportBatch, error) {
	expiresAt := time.Time{}
	if batch.ExpiresAt != nil {
		expiresAt = *batch.ExpiresAt
	}
	row, err := s.q.CreateImportBatch(ctx, gen.CreateImportBatchParams{
		ID: batch.ID, UserID: batch.UserID, Filename: batch.Filename,
		Status: batch.Status, ExpiresAt: expiresAt,
	})
	if err != nil {
		return ImportBatch{}, mapError("create import batch", err)
	}
	return importBatchFromRow(row), nil
}

// GetImportBatch returns a batch only for its owner.
func (s *Store) GetImportBatch(ctx context.Context, ownerID, batchID uuid.UUID) (ImportBatch, error) {
	row, err := s.q.GetImportBatch(ctx, gen.GetImportBatchParams{ID: batchID, UserID: ownerID})
	if err != nil {
		return ImportBatch{}, mapError("get import batch", err)
	}
	return importBatchFromRow(row), nil
}

// ImportQuery identifies one owner-bound staging batch.
type ImportQuery struct {
	OwnerID uuid.UUID
	BatchID uuid.UUID
}

// StreamImportRows invokes sink once per ordered staged row.
func (s *Store) StreamImportRows(ctx context.Context, query ImportQuery, sink func(ImportRow) error) error {
	if sink == nil {
		return errors.New("stream import rows: nil sink")
	}
	var lastRow int32
	for {
		var row ImportRow
		scanErr := s.db.QueryRow(ctx, streamImportRowsSQL, query.BatchID, query.OwnerID, lastRow).Scan(
			&row.ID, &row.BatchID, &row.RowNumber, &row.RawData,
			&row.Status, &row.ErrorDetail, &row.CreatedAt,
		)
		if errors.Is(scanErr, pgx.ErrNoRows) {
			return nil
		}
		if scanErr != nil {
			return fmt.Errorf("stream import rows: scan row: %w", scanErr)
		}
		if sinkErr := sink(row); sinkErr != nil {
			return fmt.Errorf("stream import rows: sink row: %w", sinkErr)
		}
		lastRow = row.RowNumber
	}
}

const streamImportRowsSQL = `
SELECT r.id, r.batch_id, r.row_number, r.raw_data, r.status,
       r.error_detail, r.created_at
FROM import_rows AS r
JOIN import_batches AS b ON b.id = r.batch_id
WHERE r.batch_id = $1 AND b.user_id = $2 AND r.row_number > $3
ORDER BY r.row_number ASC
LIMIT 1`

// DeleteImportBatch removes an owner-owned staging batch and its rows.
func (s *Store) DeleteImportBatch(ctx context.Context, ownerID, batchID uuid.UUID) error {
	return s.runInTx(ctx, func(txCtx context.Context, tx *Store) error {
		params := gen.DeleteImportRowsParams{BatchID: batchID, UserID: ownerID}
		if err := tx.q.DeleteImportRows(txCtx, params); err != nil {
			return mapError("delete import rows", err)
		}
		rows, err := tx.q.DeleteImportBatch(txCtx, gen.DeleteImportBatchParams{ID: batchID, UserID: ownerID})
		if err != nil {
			return mapError("delete import batch", err)
		}
		if rows == 0 {
			return ErrNotFound
		}
		return nil
	})
}

// AddImportRow appends a row only to an owner-owned batch.
func (s *Store) AddImportRow(ctx context.Context, ownerID uuid.UUID, row ImportRow) (ImportRow, error) {
	result, err := s.q.AddImportRow(ctx, gen.AddImportRowParams{
		ID: row.ID, BatchID: row.BatchID, RowNumber: row.RowNumber,
		RawData: row.RawData, Status: row.Status, ErrorDetail: row.ErrorDetail,
		UserID: ownerID,
	})
	if err != nil {
		return ImportRow{}, mapError("add import row", err)
	}
	return ImportRow{
		ID: result.ID, BatchID: result.BatchID, RowNumber: result.RowNumber,
		RawData: result.RawData, Status: result.Status,
		ErrorDetail: result.ErrorDetail, CreatedAt: result.CreatedAt,
	}, nil
}

// LockImportVehicle holds the vehicle and current epoch until the import transaction ends.
func (s *Store) LockImportVehicle(ctx context.Context, ownerID, vehicleID uuid.UUID) (EntryContext, error) {
	var current EntryContext
	err := s.db.QueryRow(ctx, `SELECT mode FROM vehicles WHERE id=$1 AND user_id=$2 FOR SHARE`,
		vehicleID, ownerID).Scan(&current.Mode)
	if err != nil {
		return EntryContext{}, mapError("lock import vehicle", err)
	}

	// Take a fresh snapshot after waiting for a concurrent mode change.
	var valid bool
	err = s.db.QueryRow(ctx, `SELECT id, ended_at IS NULL AND mode=$3
 FROM vehicle_calculation_epochs WHERE vehicle_id=$1 AND user_id=$2
 ORDER BY (ended_at IS NULL) DESC, started_at DESC LIMIT 1 FOR SHARE`,
		vehicleID, ownerID, current.Mode).Scan(&current.EpochID, &valid)
	if errors.Is(err, pgx.ErrNoRows) {
		return current, nil // Vehicles created without a profile have no epoch.
	}
	if err != nil {
		return EntryContext{}, mapError("lock import epoch", err)
	}
	if !valid {
		return EntryContext{}, ErrConflict
	}
	return current, nil
}

// DeleteImportRows removes staged data from a pending or claimed batch.
func (s *Store) DeleteImportRows(ctx context.Context, ownerID, batchID uuid.UUID) error {
	err := s.q.DeleteImportRows(ctx, gen.DeleteImportRowsParams{BatchID: batchID, UserID: ownerID})
	return mapError("delete import rows", err)
}

// UpdateImportBatch checks ownership, version and source status before a transition.
func (s *Store) UpdateImportBatch(
	ctx context.Context, ownerID, batchID uuid.UUID, status string,
	completedAt *time.Time, version int64,
) error {
	rows, err := s.q.UpdateImportBatch(ctx, gen.UpdateImportBatchParams{
		ID: batchID, UserID: ownerID, Status: status,
		CompletedAt: nullableTime(completedAt), RowVersion: version,
	})
	if err != nil {
		return mapError("update import batch", err)
	}
	if rows == 0 {
		return ErrNotFound
	}
	return nil
}

func importBatchFromRow(row gen.ImportBatch) ImportBatch {
	return ImportBatch{
		ID: row.ID, UserID: row.UserID, Filename: row.Filename,
		Status: row.Status, CreatedAt: &row.CreatedAt, ExpiresAt: &row.ExpiresAt,
		CompletedAt: timeValue(row.CompletedAt), RowVersion: row.RowVersion,
	}
}
