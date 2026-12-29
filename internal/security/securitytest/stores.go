// Package securitytest provides in-memory security stores for tests.
package securitytest

import (
	"context"
	"sync"
	"time"

	"github.com/google/uuid"

	"gitlab.com/fueltracker/fueltracker/internal/security"
)

// PATStore is an in-memory PAT store.
type PATStore struct {
	records map[string]security.PATRecord
	mu      sync.Mutex
}

// NewPATStore creates an empty store.
func NewPATStore() *PATStore { return &PATStore{records: make(map[string]security.PATRecord)} }

// Reset removes all tokens between browser scenarios.
func (s *PATStore) Reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	clear(s.records)
}

// CreatePAT stores a token by its hash.
func (s *PATStore) CreatePAT(_ context.Context, record security.PATRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.records[record.TokenHash] = record
	return nil
}

// FindPATByHash looks up a stored token.
func (s *PATStore) FindPATByHash(_ context.Context, hash string) (security.PATRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	record, ok := s.records[hash]
	if !ok {
		return security.PATRecord{}, security.ErrInvalidPAT
	}
	return record, nil
}

// TouchPAT records the most recent use.
func (s *PATStore) TouchPAT(_ context.Context, id string, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for hash, record := range s.records {
		if record.ID == id {
			record.LastUsedAt = now
			s.records[hash] = record
			return nil
		}
	}
	return security.ErrInvalidPAT
}

// ListPATs returns the test principal's tokens.
func (s *PATStore) ListPATs(_ context.Context, userID string) ([]security.PATRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var result []security.PATRecord
	for _, record := range s.records {
		if record.Principal == userID {
			result = append(result, record)
		}
	}
	return result, nil
}

// RevokePATForOwner revokes a test token belonging to the supplied owner.
func (s *PATStore) RevokePATForOwner(_ context.Context, userID, id string, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for key, record := range s.records {
		if record.ID == id && record.Principal == userID {
			record.RevokedAt = now
			s.records[key] = record
			return nil
		}
	}
	return security.ErrInvalidPAT
}

// IdempotencyStore is an in-memory Idempotency store.
type IdempotencyStore struct {
	entries map[string]security.IdempotencyEntry
	mu      sync.Mutex
}

// NewIdempotencyStore creates an empty store.
func NewIdempotencyStore() *IdempotencyStore {
	return &IdempotencyStore{entries: make(map[string]security.IdempotencyEntry)}
}

// ClaimIdempotency claims or returns a live entry.
func (s *IdempotencyStore) ClaimIdempotency(
	_ context.Context, request security.IdempotencyRequest, fingerprint [32]byte, now, expiry time.Time,
) (security.IdempotencyEntry, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	compound := request.Principal + "\x00" + request.Operation + "\x00" + request.Key
	entry, ok := s.entries[compound]
	if ok && !entry.ExpiresAt.After(now) {
		delete(s.entries, compound)
		ok = false
	}
	if !ok {
		s.entries[compound] = security.IdempotencyEntry{ID: uuid.New(), Fingerprint: fingerprint, ExpiresAt: expiry}
		return s.entries[compound], true, nil
	}
	return entry, false, nil
}

// CompleteIdempotency saves the response for the active claim.
func (s *IdempotencyStore) CompleteIdempotency(
	_ context.Context, request security.IdempotencyRequest, id uuid.UUID,
	response security.IdempotencyResponse, now time.Time,
) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	compound := request.Principal + "\x00" + request.Operation + "\x00" + request.Key
	entry, ok := s.entries[compound]
	if !ok || entry.ID != id || !entry.ExpiresAt.After(now) {
		return security.ErrIdempotencyKeyInvalid
	}
	entry.Response = response
	entry.Complete = true
	s.entries[compound] = entry
	return nil
}

// DeleteExpiredIdempotency removes claims whose retention window has elapsed.
func (s *IdempotencyStore) DeleteExpiredIdempotency(_ context.Context, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for key, entry := range s.entries {
		if !entry.ExpiresAt.After(now) {
			delete(s.entries, key)
		}
	}
	return nil
}

// RateStore is an in-memory Rate store.
type RateStore struct {
	windows map[string]security.RateWindow
	mu      sync.Mutex
}

// NewRateStore creates an empty store.
func NewRateStore() *RateStore { return &RateStore{windows: make(map[string]security.RateWindow)} }

// ConsumeRate increments a window counter.
func (s *RateStore) ConsumeRate(
	_ context.Context, subject string, now time.Time, config security.RateLimit,
) (security.RateWindow, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	window := s.windows[subject]
	if window.StartedAt.IsZero() || !now.Before(window.StartedAt.Add(config.Window)) {
		window = security.RateWindow{StartedAt: now}
	}
	window.Count++
	s.windows[subject] = window
	return window, nil
}
