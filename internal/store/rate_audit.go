package store

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"gitlab.com/fueltracker/fueltracker/internal/store/gen"
)

// RateLimitWindow is a PostgreSQL-backed request quota window.
type RateLimitWindow struct {
	StartedAt    time.Time
	BlockedUntil *time.Time
	SubjectKey   string
	RequestCount int32
	ID           uuid.UUID
}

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

// UpsertRateLimit increments a subject's current quota window.
func (s *Store) UpsertRateLimit(ctx context.Context, window RateLimitWindow) (RateLimitWindow, error) {
	row, err := s.q.UpsertRateLimit(ctx, gen.UpsertRateLimitParams{
		ID: window.ID, SubjectKey: window.SubjectKey,
		WindowStartedAt: window.StartedAt,
		BlockedUntil:    nullableTime(window.BlockedUntil),
	})
	if err != nil {
		return RateLimitWindow{}, mapError("upsert rate limit", err)
	}
	return RateLimitWindow{
		ID: row.ID, SubjectKey: row.SubjectKey, StartedAt: row.WindowStartedAt,
		RequestCount: row.RequestCount, BlockedUntil: timeValue(row.BlockedUntil),
	}, nil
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

// ListAudits returns owner-scoped events in stable descending cursor order.
func (s *Store) ListAudits(ctx context.Context, ownerID uuid.UUID, cursor *Cursor, limit int32) ([]AuditEvent, error) {
	occurredAt, id := time.Time{}, uuid.Nil
	if cursor != nil {
		occurredAt, id = cursor.OccurredAt, cursor.ID
	}
	rows, err := s.q.ListAudits(ctx, gen.ListAuditsParams{
		UserID: nullableUUID(&ownerID), Column2: occurredAt,
		Column3: id, Limit: limit,
	})
	if err != nil {
		return nil, mapError("list audit events", err)
	}
	result := make([]AuditEvent, 0, len(rows))
	for _, row := range rows {
		result = append(result, AuditEvent{
			ID: row.ID, UserID: uuidValue(row.UserID), EntityID: uuidValue(row.EntityID),
			RequestID: uuidValue(row.RequestID), Action: row.Action,
			EntityType: row.EntityType, OccurredAt: row.OccurredAt, Metadata: row.Metadata,
		})
	}
	return result, nil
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
