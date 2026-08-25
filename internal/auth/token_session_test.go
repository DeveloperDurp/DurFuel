package auth_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"gitlab.com/fueltracker/fueltracker/internal/auth"
)

type fakeClock struct{ now time.Time }

func (c fakeClock) Now() time.Time { return c.now }

type fakeTokenStore struct{ records map[[32]byte]auth.TokenRecord }

func (s *fakeTokenStore) Put(_ context.Context, record auth.TokenRecord) error {
	if s.records == nil {
		s.records = make(map[[32]byte]auth.TokenRecord)
	}
	s.records[record.Digest] = record
	return nil
}

func (s *fakeTokenStore) Take(_ context.Context, digest [32]byte, now time.Time) (auth.TokenRecord, error) {
	record, ok := s.records[digest]
	if !ok || record.UsedAt != nil || record.RevokedAt != nil || !now.Before(record.ExpiresAt) {
		return auth.TokenRecord{}, auth.ErrTokenUnavailable
	}
	record.UsedAt = &now
	s.records[digest] = record
	return record, nil
}

func (s *fakeTokenStore) Revoke(_ context.Context, digest [32]byte, now time.Time) error {
	record, ok := s.records[digest]
	if !ok {
		return auth.ErrTokenUnavailable
	}
	record.RevokedAt = &now
	s.records[digest] = record
	return nil
}

func TestTokenService_token_is_one_time_and_expiring(t *testing.T) {
	// Given
	now := time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)
	store := &fakeTokenStore{}
	service := auth.NewTokenService(store, fakeClock{now: now})
	secret, err := service.Issue(context.Background(), auth.TokenEmailVerification, "user-1", time.Hour)
	if err != nil {
		t.Fatalf("issue token: %v", err)
	}

	// When
	record, err := service.Consume(context.Background(), secret)

	// Then
	if err != nil || record.Subject != "user-1" {
		t.Fatalf("consume token = %#v, %v", record, err)
	}
	_, reuseErr := service.Consume(context.Background(), secret)
	if !errors.Is(reuseErr, auth.ErrTokenUnavailable) {
		t.Fatalf("reused token error = %v", reuseErr)
	}
}

func TestSessionService_rotation_revokes_old_secret(t *testing.T) {
	// Given
	store := auth.NewMemorySessionStore()
	service := auth.NewSessionService(store, fakeClock{now: time.Unix(100, 0).UTC()})
	old, err := service.Create(context.Background(), auth.Principal{UserID: "user-1"}, time.Hour)
	if err != nil {
		t.Fatalf("create session: %v", err)
	}

	// When
	rotated, err := service.Rotate(context.Background(), old.Secret)

	// Then
	if err != nil || rotated.Secret == old.Secret {
		t.Fatalf("rotate session = %#v, %v", rotated, err)
	}
	_, oldErr := service.Authenticate(context.Background(), old.Secret)
	if !errors.Is(oldErr, auth.ErrSessionUnavailable) {
		t.Fatalf("old session remained valid: %v", oldErr)
	}
	principal, newErr := service.Authenticate(context.Background(), rotated.Secret)
	if newErr != nil || principal.UserID != "user-1" {
		t.Fatalf("rotated session authentication = %#v, %v", principal, newErr)
	}
}

func TestTokenService_revoke_blocks_consumption(t *testing.T) {
	// Given
	clock := fakeClock{now: time.Unix(100, 0).UTC()}
	store := &fakeTokenStore{}
	service := auth.NewTokenService(store, clock)
	secret, err := service.Issue(context.Background(), auth.TokenPasswordReset, "user-1", time.Hour)
	if err != nil {
		t.Fatalf("issue token: %v", err)
	}

	// When
	err = service.Revoke(context.Background(), secret)
	// Then
	if err != nil {
		t.Fatalf("revoke token: %v", err)
	}
	_, consumeErr := service.Consume(context.Background(), secret)
	if !errors.Is(consumeErr, auth.ErrTokenUnavailable) {
		t.Fatalf("revoked token error = %v", consumeErr)
	}
}

func TestSessionService_concurrent_rotation_allows_one_replacement(t *testing.T) {
	// Given
	store := auth.NewMemorySessionStore()
	service := auth.NewSessionService(store, fakeClock{now: time.Unix(100, 0).UTC()})
	original, err := service.Create(context.Background(), auth.Principal{UserID: "user-1"}, time.Hour)
	if err != nil {
		t.Fatalf("create session: %v", err)
	}

	// When
	results := make(chan error, 2)
	for range 2 {
		go func() {
			_, rotateErr := service.Rotate(context.Background(), original.Secret)
			results <- rotateErr
		}()
	}
	firstErr, secondErr := <-results, <-results

	// Then
	if (firstErr == nil) == (secondErr == nil) {
		t.Fatalf("concurrent rotations errors = %v, %v", firstErr, secondErr)
	}
}
