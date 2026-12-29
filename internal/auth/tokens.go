package auth

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"time"

	"gitlab.com/fueltracker/fueltracker/internal/clock"
)

// ErrTokenUnavailable identifies a missing, expired, used, or revoked token.
var ErrTokenUnavailable = errors.New("token unavailable")

// TokenKind identifies the purpose of a one-time token.
type TokenKind string

const (
	// TokenEmailVerification identifies the email verification purpose.
	//nolint:gosec // this is a non-secret purpose discriminator.
	TokenEmailVerification TokenKind = "email_verification"
	// TokenPasswordReset identifies the password reset purpose.
	TokenPasswordReset TokenKind = "password_reset"
)

// TokenRecord is the digest-only persistence representation of a token.
type TokenRecord struct {
	UsedAt    *time.Time
	RevokedAt *time.Time
	ExpiresAt time.Time
	Kind      TokenKind
	Subject   string
	Digest    [32]byte
}

// TokenStore is the atomic persistence seam for one-time tokens.
type TokenStore interface {
	Put(context.Context, TokenRecord) error
	Take(context.Context, [32]byte, time.Time) (TokenRecord, error)
	Revoke(context.Context, [32]byte, time.Time) error
}

// TokenService issues and consumes one-time token secrets.
type TokenService struct {
	store TokenStore
	clock clock.Clock
}

// NewTokenService constructs a token service.
func NewTokenService(store TokenStore, clock clock.Clock) TokenService {
	return TokenService{store: store, clock: clock}
}

// NewTokenRecord prepares a secret and its digest-only record for transactional issuance.
func NewTokenRecord(kind TokenKind, subject string, expires time.Time) (string, TokenRecord, error) {
	secret, digest, err := newSecret()
	if err != nil {
		return "", TokenRecord{}, err
	}
	return secret, TokenRecord{Digest: digest, Kind: kind, Subject: subject, ExpiresAt: expires}, nil
}

// Issue creates a high-entropy token and returns its secret once.
func (s TokenService) Issue(
	ctx context.Context, kind TokenKind, subject string, lifetime time.Duration,
) (string, error) {
	secret, record, err := NewTokenRecord(kind, subject, s.clock.Now().Add(lifetime))
	if err != nil {
		return "", err
	}
	if err = s.store.Put(ctx, record); err != nil {
		return "", fmt.Errorf("store token: %w", err)
	}
	return secret, nil
}

// Consume atomically marks a valid token as used.
func (s TokenService) Consume(ctx context.Context, secret string) (TokenRecord, error) {
	digest := sha256.Sum256([]byte(secret))
	record, err := s.store.Take(ctx, digest, s.clock.Now())
	if err != nil {
		return TokenRecord{}, fmt.Errorf("consume token: %w", err)
	}
	return record, nil
}
