package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"time"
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
type TokenRecord struct { //nolint:govet // persistence field order mirrors the T7 token seam.
	Digest    [32]byte
	ExpiresAt time.Time
	Kind      TokenKind
	Subject   string
	UsedAt    *time.Time
	RevokedAt *time.Time
}

// TokenStore is the atomic persistence seam for one-time tokens.
type TokenStore interface {
	Put(context.Context, TokenRecord) error
	Take(context.Context, [32]byte, time.Time) (TokenRecord, error)
	Revoke(context.Context, [32]byte, time.Time) error
}

// TokenService issues, consumes, and revokes one-time token secrets.
type TokenService struct {
	store TokenStore
	clock Clock
}

// NewTokenService constructs a token service.
func NewTokenService(store TokenStore, clock Clock) TokenService {
	return TokenService{store: store, clock: clock}
}

// Issue creates a high-entropy token and returns its secret once.
func (s TokenService) Issue(
	ctx context.Context, kind TokenKind, subject string, lifetime time.Duration,
) (string, error) {
	bytes := make([]byte, 32)
	if _, err := rand.Read(bytes); err != nil {
		return "", fmt.Errorf("generate token: %w", err)
	}
	secret := hex.EncodeToString(bytes)
	digest := sha256.Sum256([]byte(secret))
	record := TokenRecord{Digest: digest, Kind: kind, Subject: subject, ExpiresAt: s.clock.Now().Add(lifetime)}
	if err := s.store.Put(ctx, record); err != nil {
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

// Revoke invalidates a token without revealing its secret.
func (s TokenService) Revoke(ctx context.Context, secret string) error {
	if err := s.store.Revoke(ctx, sha256.Sum256([]byte(secret)), s.clock.Now()); err != nil {
		return fmt.Errorf("revoke token: %w", err)
	}
	return nil
}
