package security

import (
	"context"
	"strings"
	"time"
)

// AuditEvent is the redaction-safe event shape passed to T7.
type AuditEvent struct {
	Metadata   map[string]string
	OccurredAt time.Time
	Principal  string
	Action     string
	EntityType string
	EntityID   string
}

// AuditStore is the T7 append-only audit persistence seam.
type AuditStore interface {
	AppendAudit(context.Context, AuditEvent) error
}

// RecordAudit redacts sensitive metadata before persistence.
func RecordAudit(ctx context.Context, store AuditStore, event AuditEvent) error {
	return store.AppendAudit(ctx, RedactAudit(event))
}

// RedactAudit copies an event while removing token and credential material.
func RedactAudit(event AuditEvent) AuditEvent {
	redacted := event
	redacted.Metadata = make(map[string]string, len(event.Metadata))
	for key, value := range event.Metadata {
		lower := strings.ToLower(key)
		secretKey := strings.Contains(lower, "token") || strings.Contains(lower, "secret") ||
			strings.Contains(lower, "authorization") || strings.Contains(lower, "password") ||
			strings.Contains(lower, "credential")
		secretValue := strings.Contains(value, tokenPrefix) || strings.HasPrefix(strings.ToLower(value), "bearer ")
		if secretKey || secretValue {
			redacted.Metadata[key] = "[REDACTED]"
			continue
		}
		redacted.Metadata[key] = value
	}
	return redacted
}
