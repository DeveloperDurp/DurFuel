package store

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"

	"gitlab.com/fueltracker/fueltracker/internal/security"
)

const consumeRateSQL = `INSERT INTO auth_rate_limit_windows
(id,subject_key,window_started_at,request_count) VALUES ($1,$2,$3,1)
ON CONFLICT (subject_key,window_started_at)
DO UPDATE SET request_count=auth_rate_limit_windows.request_count+1
RETURNING window_started_at,request_count`

const appendAuditSQL = `INSERT INTO audit_events
(id,user_id,action,entity_type,entity_id,metadata) VALUES ($1,$2,$3,$4,$5,$6)`

// ConsumeRate atomically increments a fixed PostgreSQL quota window.
func (s *Store) ConsumeRate(
	ctx context.Context, subject string, now time.Time, config security.RateLimit,
) (security.RateWindow, error) {
	startedAt := now.UTC().Truncate(config.Window)
	var window security.RateWindow
	err := s.db.QueryRow(ctx, consumeRateSQL, uuid.New(), subject, startedAt).Scan(&window.StartedAt, &window.Count)
	if err != nil {
		return security.RateWindow{}, mapError("consume rate limit", err)
	}
	return window, nil
}

// AppendAudit redacts metadata before writing the append-only audit row.
func (s *Store) AppendAudit(ctx context.Context, event security.AuditEvent) error {
	redacted := security.RedactAudit(event)
	metadata, err := json.Marshal(redacted.Metadata)
	if err != nil {
		return fmt.Errorf("marshal audit metadata: %w", err)
	}
	var userID, entityID *uuid.UUID
	if redacted.Principal != "" {
		parsed, parseErr := uuid.Parse(redacted.Principal)
		if parseErr != nil {
			return fmt.Errorf("parse audit principal: %w", parseErr)
		}
		userID = &parsed
	}
	if redacted.EntityID != "" {
		parsed, parseErr := uuid.Parse(redacted.EntityID)
		if parseErr != nil {
			return fmt.Errorf("parse audit entity: %w", parseErr)
		}
		entityID = &parsed
	}
	if redacted.OccurredAt.IsZero() {
		_, err = s.db.Exec(
			ctx, appendAuditSQL, uuid.New(), nullableUUID(userID), redacted.Action,
			redacted.EntityType, nullableUUID(entityID), metadata,
		)
		return mapError("append audit event", err)
	}
	_, err = s.CreateAudit(ctx, AuditEvent{
		ID: uuid.New(), UserID: userID, EntityID: entityID, Action: redacted.Action,
		EntityType: redacted.EntityType, OccurredAt: redacted.OccurredAt, Metadata: metadata,
	})
	return err
}

var (
	_ security.RateStore  = (*Store)(nil)
	_ security.AuditStore = (*Store)(nil)
)
