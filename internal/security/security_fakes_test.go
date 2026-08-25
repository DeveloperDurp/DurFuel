package security

import (
	"context"
	"sync"
	"time"
)

type fakePATStore struct {
	records map[string]PATRecord
	mu      sync.Mutex
}

func NewFakePATStore() *fakePATStore { return &fakePATStore{records: make(map[string]PATRecord)} }

func (s *fakePATStore) CreatePAT(_ context.Context, record PATRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.records[record.TokenHash] = record
	return nil
}

func (s *fakePATStore) FindPATByHash(_ context.Context, hash string) (PATRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	record, ok := s.records[hash]
	if !ok {
		return PATRecord{}, ErrInvalidPAT
	}
	return record, nil
}

func (s *fakePATStore) TouchPAT(_ context.Context, id string, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for hash, record := range s.records {
		if record.ID == id {
			record.LastUsedAt = now
			s.records[hash] = record
			return nil
		}
	}
	return ErrInvalidPAT
}

func (s *fakePATStore) RevokePAT(_ context.Context, id string, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for hash, record := range s.records {
		if record.ID == id {
			record.RevokedAt = now
			s.records[hash] = record
			return nil
		}
	}
	return ErrInvalidPAT
}

type fakeIdempotencyStore struct {
	entries map[string]IdempotencyEntry
	mu      sync.Mutex
}

func NewFakeIdempotencyStore() *fakeIdempotencyStore {
	return &fakeIdempotencyStore{entries: make(map[string]IdempotencyEntry)}
}

func (s *fakeIdempotencyStore) ClaimIdempotency(_ context.Context, principal, operation, key string, fingerprint [32]byte, expiry time.Time) (IdempotencyEntry, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	compound := principal + "\x00" + operation + "\x00" + key
	entry, ok := s.entries[compound]
	if ok && !entry.ExpiresAt.After(expiry.Add(-24*time.Hour)) {
		delete(s.entries, compound)
		ok = false
	}
	if !ok {
		s.entries[compound] = IdempotencyEntry{Fingerprint: fingerprint, ExpiresAt: expiry}
		return IdempotencyEntry{}, true, nil
	}
	return entry, false, nil
}

func (s *fakeIdempotencyStore) CompleteIdempotency(_ context.Context, principal, operation, key string, response IdempotencyResponse) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	compound := principal + "\x00" + operation + "\x00" + key
	entry, ok := s.entries[compound]
	if !ok {
		return ErrIdempotencyKeyInvalid
	}
	entry.Response = response
	entry.Complete = true
	s.entries[compound] = entry
	return nil
}

func (s *fakeIdempotencyStore) DeleteExpiredIdempotency(_ context.Context, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for key, entry := range s.entries {
		if !entry.ExpiresAt.After(now) {
			delete(s.entries, key)
		}
	}
	return nil
}

type fakeRateStore struct {
	windows map[string]RateWindow
	mu      sync.Mutex
}

func NewFakeRateStore() *fakeRateStore { return &fakeRateStore{windows: make(map[string]RateWindow)} }

func (s *fakeRateStore) ConsumeRate(_ context.Context, subject string, now time.Time, config RateLimit) (RateWindow, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	window := s.windows[subject]
	if window.StartedAt.IsZero() || !now.Before(window.StartedAt.Add(config.Window)) {
		window = RateWindow{StartedAt: now}
	}
	window.Count++
	s.windows[subject] = window
	return window, nil
}
