// Package securitytest provides in-memory security stores for tests.
package securitytest

import (
	"context"
	"sync"
	"time"

	"gitlab.com/fueltracker/fueltracker/internal/security"
)

// PATStore is an in-memory PAT store.
type PATStore struct {
	records map[string]security.PATRecord
	mu      sync.Mutex
}

// NewPATStore creates an empty store.
func NewPATStore() *PATStore { return &PATStore{records: make(map[string]security.PATRecord)} }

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
	_ context.Context, principal, operation, key string, fingerprint [32]byte, expiry time.Time,
) (security.IdempotencyEntry, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	compound := principal + "\x00" + operation + "\x00" + key
	entry, ok := s.entries[compound]
	if ok && !entry.ExpiresAt.After(expiry.Add(-24*time.Hour)) {
		delete(s.entries, compound)
		ok = false
	}
	if !ok {
		s.entries[compound] = security.IdempotencyEntry{Fingerprint: fingerprint, ExpiresAt: expiry}
		return security.IdempotencyEntry{}, true, nil
	}
	return entry, false, nil
}

// CompleteIdempotency saves the response for replay.
func (s *IdempotencyStore) CompleteIdempotency(
	_ context.Context, principal, operation, key string, response security.IdempotencyResponse,
) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	compound := principal + "\x00" + operation + "\x00" + key
	entry, ok := s.entries[compound]
	if !ok {
		return security.ErrIdempotencyKeyInvalid
	}
	entry.Response = response
	entry.Complete = true
	s.entries[compound] = entry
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
