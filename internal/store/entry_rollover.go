package store

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const (
	currentEpochForUpdateSQL = `
SELECT id FROM vehicle_calculation_epochs
WHERE vehicle_id=$1 AND user_id=$2 AND ended_at IS NULL
ORDER BY started_at DESC LIMIT 1 FOR UPDATE`
	closeEpochSQL  = `UPDATE vehicle_calculation_epochs SET ended_at=$1 WHERE id=$2`
	createEpochSQL = `
INSERT INTO vehicle_calculation_epochs
(id,vehicle_id,user_id,mode,started_at) VALUES ($1,$2,$3,$4,$5)`
)

// CreateEntryRolloverTransactional starts an epoch and creates its first entry atomically.
func (s *Store) CreateEntryRolloverTransactional(
	ctx context.Context, input EntryInput, mode string, startedAt time.Time,
) (Entry, error) {
	var created Entry
	err := s.InTransaction(ctx, func(txCtx context.Context, tx *Store) error {
		var previous uuid.UUID
		if scanErr := tx.db.QueryRow(txCtx, currentEpochForUpdateSQL,
			input.VehicleID, input.UserID,
		).Scan(&previous); scanErr == nil {
			if _, updateErr := tx.db.Exec(txCtx, closeEpochSQL, startedAt, previous); updateErr != nil {
				return updateErr
			}
		} else if !errors.Is(scanErr, pgx.ErrNoRows) {
			return mapError("lock active epoch", scanErr)
		}
		input.EpochID = uuid.New()
		_, epochErr := tx.db.Exec(txCtx, createEpochSQL,
			input.EpochID, input.VehicleID, input.UserID, mode, startedAt,
		)
		if epochErr != nil {
			return epochErr
		}
		var createErr error
		created, createErr = tx.CreateEntry(txCtx, input)
		if createErr != nil {
			return createErr
		}
		return tx.auditEntryMutation(txCtx, input.UserID, input.VehicleID, input.ID, "create_rollover")
	})
	return created, err
}
