package auth_test

import (
	"errors"
	"testing"
	"time"

	"gitlab.com/fueltracker/fueltracker/internal/auth"
	"gitlab.com/fueltracker/fueltracker/internal/auth/authtest"
)

type fakeClock struct{ now time.Time }

func (c fakeClock) Now() time.Time { return c.now }

func TestTokenService_token_is_one_time_and_expiring(t *testing.T) {
	// Given
	now := time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)
	store := authtest.NewTokens()
	clock := &fakeClock{now: now}
	service := auth.NewTokenService(store, clock)
	secret, err := service.Issue(t.Context(), auth.TokenEmailVerification, "user-1", time.Hour)
	if err != nil {
		t.Fatalf("issue token: %v", err)
	}

	// When
	record, err := service.Consume(t.Context(), secret)

	// Then
	if err != nil || record.Subject != "user-1" || !record.ExpiresAt.Equal(now.Add(time.Hour)) {
		t.Fatalf("consume token = %#v, %v", record, err)
	}
	_, reuseErr := service.Consume(t.Context(), secret)
	if !errors.Is(reuseErr, auth.ErrTokenUnavailable) {
		t.Fatalf("reused token error = %v", reuseErr)
	}
	secret, err = service.Issue(t.Context(), auth.TokenPasswordReset, "user-1", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	clock.now = now.Add(time.Hour + time.Second)
	if _, err = service.Consume(t.Context(), secret); !errors.Is(err, auth.ErrTokenUnavailable) {
		t.Fatalf("expired token: %v", err)
	}
}

func TestSessionService_rotation_revokes_old_secret(t *testing.T) {
	// Given
	store := authtest.NewSessions()
	service := auth.NewSessionService(store, fakeClock{now: time.Unix(100, 0).UTC()})
	old, err := service.Create(t.Context(), auth.Principal{UserID: "user-1"}, time.Hour)
	if err != nil {
		t.Fatalf("create session: %v", err)
	}

	// When
	rotated, err := service.Rotate(t.Context(), old.Secret)

	// Then
	if err != nil || rotated.Secret == old.Secret {
		t.Fatalf("rotate session = %#v, %v", rotated, err)
	}
	_, oldErr := service.Authenticate(t.Context(), old.Secret)
	if !errors.Is(oldErr, auth.ErrSessionUnavailable) {
		t.Fatalf("old session remained valid: %v", oldErr)
	}
	principal, newErr := service.Authenticate(t.Context(), rotated.Secret)
	if newErr != nil || principal.UserID != "user-1" {
		t.Fatalf("rotated session authentication = %#v, %v", principal, newErr)
	}
}
