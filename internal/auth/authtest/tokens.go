package authtest

import (
	"context"
	"sync"
	"time"

	"gitlab.com/fueltracker/fueltracker/internal/auth"
)

// Tokens holds test token records by digest.
type Tokens struct {
	records map[[32]byte]auth.TokenRecord
	mu      sync.Mutex
}

// NewTokens returns an empty token store.
func NewTokens() *Tokens { return &Tokens{records: make(map[[32]byte]auth.TokenRecord)} }

// Put stores one token.
func (f *Tokens) Put(_ context.Context, record auth.TokenRecord) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.records[record.Digest] = record
	return nil
}

// Take consumes one live token.
func (f *Tokens) Take(_ context.Context, digest [32]byte, now time.Time) (auth.TokenRecord, error) {
	return f.TakeFor(digest, now, "")
}

// TakeFor consumes a live token that matches the requested purpose.
func (f *Tokens) TakeFor(digest [32]byte, now time.Time, kind auth.TokenKind) (auth.TokenRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.liveFor(digest, now, kind) {
		return auth.TokenRecord{}, auth.ErrTokenUnavailable
	}
	record := f.records[digest]
	record.UsedAt = &now
	f.records[digest] = record
	return record, nil
}

// LiveFor reports whether a token is eligible without consuming it.
func (f *Tokens) LiveFor(digest [32]byte, now time.Time, kind auth.TokenKind) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.liveFor(digest, now, kind)
}

func (f *Tokens) liveFor(digest [32]byte, now time.Time, kind auth.TokenKind) bool {
	record, ok := f.records[digest]
	return ok && (kind == "" || record.Kind == kind) && record.UsedAt == nil &&
		record.RevokedAt == nil && now.Before(record.ExpiresAt)
}

// Revoke invalidates a token.
func (f *Tokens) Revoke(_ context.Context, digest [32]byte, now time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	record, ok := f.records[digest]
	if !ok {
		return auth.ErrTokenUnavailable
	}
	record.RevokedAt = &now
	f.records[digest] = record
	return nil
}
