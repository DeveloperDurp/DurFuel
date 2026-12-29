// Package auth contains credential, session, token, and authorization primitives.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"time"

	"gitlab.com/fueltracker/fueltracker/internal/clock"
)

// ErrSessionUnavailable identifies a missing, expired, or revoked session.
var ErrSessionUnavailable = errors.New("session unavailable")

// SessionRecord is the digest-only persistence representation of a session.
type SessionRecord struct {
	RevokedAt *time.Time
	ExpiresAt time.Time
	Principal Principal
	Digest    [32]byte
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
	clock clock.Clock
}

// NewSessionService constructs a session service.
func NewSessionService(store SessionStore, clock clock.Clock) SessionService {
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
		return "", [32]byte{}, fmt.Errorf("generate secret: %w", err)
	}
	secret := hex.EncodeToString(bytes)
	return secret, sha256.Sum256([]byte(secret)), nil
}
