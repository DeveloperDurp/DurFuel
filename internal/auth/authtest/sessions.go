// Package authtest provides in-memory stores for authentication tests.
package authtest

import (
	"context"
	"sync"
	"time"

	"gitlab.com/fueltracker/fueltracker/internal/auth"
)

// Sessions is a concurrency-safe test store that never stores raw secrets.
type Sessions struct {
	records map[[32]byte]auth.SessionRecord
	mu      sync.RWMutex
}

// NewSessions constructs an empty session fake.
func NewSessions() *Sessions {
	return &Sessions{records: make(map[[32]byte]auth.SessionRecord)}
}

// Put stores a digest-only session record.
func (s *Sessions) Put(_ context.Context, record auth.SessionRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.records[record.Digest] = record
	return nil
}

// Get retrieves a live session record.
func (s *Sessions) Get(_ context.Context, digest [32]byte, now time.Time) (auth.SessionRecord, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	record, ok := s.records[digest]
	if !ok || record.RevokedAt != nil || !now.Before(record.ExpiresAt) {
		return auth.SessionRecord{}, auth.ErrSessionUnavailable
	}
	return record, nil
}

// Revoke marks a session unusable.
func (s *Sessions) Revoke(_ context.Context, digest [32]byte, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	record, ok := s.records[digest]
	if !ok {
		return auth.ErrSessionUnavailable
	}
	record.RevokedAt = &now
	s.records[digest] = record
	return nil
}

// Rotate replaces a live session while holding the store lock.
func (s *Sessions) Rotate(
	_ context.Context, oldDigest, newDigest [32]byte, now time.Time,
) (auth.SessionRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	old, ok := s.records[oldDigest]
	if !ok || old.RevokedAt != nil || !now.Before(old.ExpiresAt) {
		return auth.SessionRecord{}, auth.ErrSessionUnavailable
	}
	old.RevokedAt = &now
	s.records[oldDigest] = old
	replacement := auth.SessionRecord{Digest: newDigest, Principal: old.Principal, ExpiresAt: old.ExpiresAt}
	s.records[newDigest] = replacement
	return replacement, nil
}

// RevokeAll invalidates only sessions belonging to the selected user.
func (s *Sessions) RevokeAll(_ context.Context, userID auth.UserID, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for digest, record := range s.records {
		if record.Principal.UserID == userID {
			record.RevokedAt = &now
			s.records[digest] = record
		}
	}
	return nil
}
