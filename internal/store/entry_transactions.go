package store

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// EntryMutation identifies a versioned owner-scoped mutation.
type EntryMutation struct {
	Action    string
	OwnerID   uuid.UUID
	VehicleID uuid.UUID
	EntryID   uuid.UUID
	Version   int64
}

// CreateEntryTransactional creates an entry and audit row atomically.
func (s *Store) CreateEntryTransactional(ctx context.Context, input EntryInput) (Entry, error) {
	var created Entry
	err := s.InTransaction(ctx, func(txCtx context.Context, tx *Store) error {
		var err error
		created, err = tx.CreateEntry(txCtx, input)
		if err != nil {
			return err
		}
		return tx.auditEntryMutation(txCtx, input.UserID, input.VehicleID, input.ID, "create")
	})
	return created, err
}

// UpdateEntryTransactional updates an entry and audit row atomically.
func (s *Store) UpdateEntryTransactional(ctx context.Context, input EntryInput, version int64) (Entry, error) {
	var updated Entry
	err := s.InTransaction(ctx, func(txCtx context.Context, tx *Store) error {
		var err error
		updated, err = tx.UpdateEntryAndGet(txCtx, input, version)
		if err != nil {
			return err
		}
		return tx.auditEntryMutation(txCtx, input.UserID, input.VehicleID, input.ID, "update")
	})
	return updated, err
}

// DeleteEntryTransactional deletes an entry and audit row atomically.
func (s *Store) DeleteEntryTransactional(
	ctx context.Context, ownerID, vehicleID, entryID uuid.UUID, version int64,
) (Entry, error) {
	var deleted Entry
	err := s.InTransaction(ctx, func(txCtx context.Context, tx *Store) error {
		var err error
		deleted, err = tx.DeleteEntryAndGet(txCtx, ownerID, vehicleID, entryID, version)
		if err != nil {
			return err
		}
		return tx.auditEntryMutation(txCtx, ownerID, vehicleID, entryID, "delete")
	})
	return deleted, err
}

func (s *Store) auditEntryMutation(ctx context.Context, ownerID, vehicleID, entryID uuid.UUID, action string) error {
	metadata, err := json.Marshal(map[string]string{"vehicle_id": vehicleID.String(), "entry_id": entryID.String()})
	if err != nil {
		return err
	}
	_, err = s.CreateAudit(ctx, AuditEvent{
		ID: uuid.New(), UserID: &ownerID, EntityID: &entryID, Action: action,
		EntityType: "fuel_entry", OccurredAt: time.Now().UTC(), Metadata: metadata,
	})
	return err
}
