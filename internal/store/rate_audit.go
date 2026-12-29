package store

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"gitlab.com/fueltracker/fueltracker/internal/store/gen"
)

// AuditEvent is a redaction-ready owner audit record.
type AuditEvent struct {
	OccurredAt time.Time
	UserID     *uuid.UUID
	EntityID   *uuid.UUID
	RequestID  *uuid.UUID
	Action     string
	EntityType string
	Metadata   json.RawMessage
	ID         uuid.UUID
}

// CreateAudit persists an audit event.
func (s *Store) CreateAudit(ctx context.Context, event AuditEvent) (AuditEvent, error) {
	row, err := s.q.CreateAudit(ctx, gen.CreateAuditParams{
		ID: event.ID, UserID: nullableUUID(event.UserID), Action: event.Action,
		EntityType: event.EntityType, EntityID: nullableUUID(event.EntityID),
		OccurredAt: event.OccurredAt, RequestID: nullableUUID(event.RequestID),
		Metadata: event.Metadata,
	})
	if err != nil {
		return AuditEvent{}, mapError("create audit event", err)
	}
	return AuditEvent{
		ID: row.ID, UserID: uuidValue(row.UserID), EntityID: uuidValue(row.EntityID),
		RequestID: uuidValue(row.RequestID), Action: row.Action,
		EntityType: row.EntityType, OccurredAt: row.OccurredAt, Metadata: row.Metadata,
	}, nil
}

func nullableUUID(value *uuid.UUID) pgtype.UUID {
	if value == nil {
		return pgtype.UUID{}
	}
	return pgtype.UUID{Bytes: *value, Valid: true}
}

func uuidValue(value pgtype.UUID) *uuid.UUID {
	if !value.Valid {
		return nil
	}
	result := uuid.UUID(value.Bytes)
	return &result
}
