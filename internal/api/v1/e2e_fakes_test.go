package v1

import (
	"context"
	"sync"
	"time"

	"gitlab.com/fueltracker/fueltracker/internal/security"
)

type e2eClock struct{ now time.Time }

func (clock e2eClock) Now() time.Time { return clock.now }

type e2ePATStore struct {
	records map[string]security.PATRecord
	mu      sync.Mutex
}

func newE2EPATStore() *e2ePATStore {
	return &e2ePATStore{records: make(map[string]security.PATRecord)}
}

func (store *e2ePATStore) CreatePAT(_ context.Context, record security.PATRecord) error {
	store.mu.Lock()
	defer store.mu.Unlock()
	store.records[record.TokenHash] = record
	return nil
}

func (store *e2ePATStore) FindPATByHash(_ context.Context, hash string) (security.PATRecord, error) {
	store.mu.Lock()
	defer store.mu.Unlock()
	record, ok := store.records[hash]
	if !ok {
		return security.PATRecord{}, security.ErrInvalidPAT
	}
	return record, nil
}

func (store *e2ePATStore) TouchPAT(_ context.Context, _ string, _ time.Time) error { return nil }

func (store *e2ePATStore) RevokePAT(_ context.Context, id string, _ time.Time) error {
	store.mu.Lock()
	defer store.mu.Unlock()
	for hash, record := range store.records {
		if record.ID == id {
			record.RevokedAt = time.Unix(1, 0).UTC()
			store.records[hash] = record
			return nil
		}
	}
	return security.ErrInvalidPAT
}

type e2eRateStore struct {
	counts map[string]int
	mu     sync.Mutex
}

func (store *e2eRateStore) ConsumeRate(_ context.Context, subject string, now time.Time, _ security.RateLimit) (security.RateWindow, error) {
	store.mu.Lock()
	defer store.mu.Unlock()
	store.counts[subject]++
	return security.RateWindow{StartedAt: now, Count: store.counts[subject]}, nil
}
