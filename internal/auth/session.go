package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"
)

// ErrSessionUnavailable identifies a missing, expired, or revoked session.
var ErrSessionUnavailable = errors.New("session unavailable")

// SessionRecord is the digest-only persistence representation of a session.
type SessionRecord struct { //nolint:govet // persistence field order mirrors the T7 session seam.
	Digest    [32]byte
	ExpiresAt time.Time
	RevokedAt *time.Time
	Principal Principal
}

// SessionStore is the persistence seam for server-side sessions.
type SessionStore interface {
	Put(context.Context, SessionRecord) error
	Get(context.Context, [32]byte, time.Time) (SessionRecord, error)
	Revoke(context.Context, [32]byte, time.Time) error
	Rotate(context.Context, [32]byte, [32]byte, time.Time) (SessionRecord, error)
}

// Session contains a raw secret only at the issuance boundary.
type Session struct {
	ExpiresAt time.Time
	Secret    string
}

// SessionService manages expiring, rotating, and revocable sessions.
type SessionService struct {
	store SessionStore
	clock Clock
}

// NewSessionService constructs a session service.
func NewSessionService(store SessionStore, clock Clock) SessionService {
	return SessionService{store: store, clock: clock}
}

// Create issues a high-entropy session secret and stores only its digest.
func (s SessionService) Create(ctx context.Context, principal Principal, lifetime time.Duration) (Session, error) {
	secret, digest, err := newSecret()
	if err != nil {
		return Session{}, err
	}
	expires := s.clock.Now().Add(lifetime)
	storeErr := s.store.Put(ctx, SessionRecord{Digest: digest, Principal: principal, ExpiresAt: expires})
	if storeErr != nil {
		return Session{}, fmt.Errorf("store session: %w", storeErr)
	}
	return Session{Secret: secret, ExpiresAt: expires}, nil
}

// Authenticate validates a session secret and returns its principal.
func (s SessionService) Authenticate(ctx context.Context, secret string) (Principal, error) {
	record, err := s.store.Get(ctx, sha256.Sum256([]byte(secret)), s.clock.Now())
	if err != nil {
		return Principal{}, fmt.Errorf("authenticate session: %w", err)
	}
	return record.Principal, nil
}

// Rotate revokes a valid session and issues a replacement.
func (s SessionService) Rotate(ctx context.Context, secret string) (Session, error) {
	digest := sha256.Sum256([]byte(secret))
	replacementSecret, newDigest, err := newSecret()
	if err != nil {
		return Session{}, err
	}
	record, rotateErr := s.store.Rotate(ctx, digest, newDigest, s.clock.Now())
	if rotateErr != nil {
		return Session{}, fmt.Errorf("rotate session atomically: %w", rotateErr)
	}
	return Session{Secret: replacementSecret, ExpiresAt: record.ExpiresAt}, nil
}

// Logout revokes a session secret.
func (s SessionService) Logout(ctx context.Context, secret string) error {
	if err := s.store.Revoke(ctx, sha256.Sum256([]byte(secret)), s.clock.Now()); err != nil {
		return fmt.Errorf("revoke session: %w", err)
	}
	return nil
}

// NewSessionCookie builds the browser session cookie for the current environment.
func NewSessionCookie(secret string, expiresAt time.Time, production bool) *http.Cookie {
	return &http.Cookie{
		Name: "session", Value: secret, Path: "/", Expires: expiresAt,
		HttpOnly: true, Secure: production, SameSite: http.SameSiteLaxMode,
	}
}

func newSecret() (string, [32]byte, error) {
	bytes := make([]byte, 32)
	if _, err := rand.Read(bytes); err != nil {
		return "", [32]byte{}, fmt.Errorf("generate session secret: %w", err)
	}
	secret := hex.EncodeToString(bytes)
	return secret, sha256.Sum256([]byte(secret)), nil
}

// MemorySessionStore is a concurrency-safe test store that never stores raw secrets.
type MemorySessionStore struct {
	records map[[32]byte]SessionRecord
	mu      sync.RWMutex
}

// NewMemorySessionStore constructs an empty session fake.
func NewMemorySessionStore() *MemorySessionStore {
	return &MemorySessionStore{records: make(map[[32]byte]SessionRecord)}
}

// Put stores a digest-only session record.
func (s *MemorySessionStore) Put(_ context.Context, record SessionRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.records[record.Digest] = record
	return nil
}

// Get retrieves a live session record.
func (s *MemorySessionStore) Get(_ context.Context, digest [32]byte, now time.Time) (SessionRecord, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	record, ok := s.records[digest]
	if !ok || record.RevokedAt != nil || !now.Before(record.ExpiresAt) {
		return SessionRecord{}, ErrSessionUnavailable
	}
	return record, nil
}

// Revoke marks a session unusable.
func (s *MemorySessionStore) Revoke(_ context.Context, digest [32]byte, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	record, ok := s.records[digest]
	if !ok {
		return ErrSessionUnavailable
	}
	record.RevokedAt = &now
	s.records[digest] = record
	return nil
}

// Rotate replaces a live session while holding the store lock.
func (s *MemorySessionStore) Rotate(
	_ context.Context, oldDigest, newDigest [32]byte, now time.Time,
) (SessionRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	old, ok := s.records[oldDigest]
	if !ok || old.RevokedAt != nil || !now.Before(old.ExpiresAt) {
		return SessionRecord{}, ErrSessionUnavailable
	}
	old.RevokedAt = &now
	s.records[oldDigest] = old
	replacement := SessionRecord{Digest: newDigest, Principal: old.Principal, ExpiresAt: old.ExpiresAt}
	s.records[newDigest] = replacement
	return replacement, nil
}
