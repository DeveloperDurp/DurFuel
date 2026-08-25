package store

import (
	"context"
	"time"

	"github.com/google/uuid"

	"gitlab.com/fueltracker/fueltracker/internal/store/gen"
)

// CreateSession persists an owner-scoped session.
func (s *Store) CreateSession(ctx context.Context, session Session) (Session, error) {
	row, err := s.q.CreateSession(ctx, gen.CreateSessionParams{
		ID: session.ID, UserID: session.UserID, SessionTokenHash: session.Hash,
		ExpiresAt: session.ExpiresAt,
	})
	if err != nil {
		return Session{}, mapError("create session", err)
	}
	return sessionFromRow(row), nil
}

// GetActiveSession returns a live session only for its owner.
func (s *Store) GetActiveSession(ctx context.Context, ownerID, sessionID uuid.UUID, now time.Time) (Session, error) {
	row, err := s.q.GetActiveSession(ctx, gen.GetActiveSessionParams{ID: sessionID, UserID: ownerID, ExpiresAt: now})
	if err != nil {
		return Session{}, mapError("get active session", err)
	}
	return sessionFromRow(row), nil
}

// RevokeSession revokes an owner-scoped session when version matches.
func (s *Store) RevokeSession(
	ctx context.Context, ownerID, sessionID uuid.UUID, version int64, revokedAt time.Time,
) error {
	rows, err := s.q.RevokeSession(ctx, gen.RevokeSessionParams{
		ID: sessionID, UserID: ownerID, RevokedAt: nullableTime(&revokedAt),
		RowVersion: version,
	})
	if err != nil {
		return mapError("revoke session", err)
	}
	if rows == 0 {
		return ErrNotFound
	}
	return nil
}

func sessionFromRow(row gen.Session) Session {
	return Session{
		ID: row.ID, UserID: row.UserID, Hash: row.SessionTokenHash,
		ExpiresAt: row.ExpiresAt, RevokedAt: timeValue(row.RevokedAt),
		CreatedAt: row.CreatedAt, LastSeenAt: row.LastSeenAt,
		RowVersion: row.RowVersion,
	}
}
