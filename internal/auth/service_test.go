package auth_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"gitlab.com/fueltracker/fueltracker/internal/auth"
	"gitlab.com/fueltracker/fueltracker/internal/mail"
)

type serviceUserStore struct {
	err  error
	user auth.UserRecord
}

func (s serviceUserStore) GetByEmail(_ context.Context, email auth.Email) (auth.UserRecord, error) {
	if s.err != nil || email != s.user.Email {
		return auth.UserRecord{}, auth.ErrUserNotFound
	}
	return s.user, nil
}

func TestService_reset_is_generic_for_unknown_users_and_mail_failures(t *testing.T) {
	// Given
	email, err := auth.NewEmail("alice@example.com")
	if err != nil {
		t.Fatalf("email: %v", err)
	}
	hasher := auth.NewPasswordHasher(auth.PasswordParameters{Memory: 8 * 1024, Iterations: 1, Parallelism: 1})
	password, err := hasher.Hash("password")
	if err != nil {
		t.Fatalf("password: %v", err)
	}
	clock := fakeClock{now: time.Unix(100, 0).UTC()}
	tokenStore := &fakeTokenStore{}
	fakeMailer := mail.NewFake()
	service := auth.NewService(auth.ServiceConfig{Users: serviceUserStore{user: auth.UserRecord{ID: "user-1", Email: email, PasswordHash: password}}, Tokens: auth.NewTokenService(tokenStore, clock), Mailer: fakeMailer, ResetLifetime: time.Hour, ResetURL: func(secret string) string { return "https://example.test/reset?token=" + secret }})

	// When
	known, knownErr := service.RequestPasswordReset(context.Background(), email)
	unknownEmail, err := auth.NewEmail("unknown@example.com")
	if err != nil {
		t.Fatalf("unknown email: %v", err)
	}
	unknown, unknownErr := service.RequestPasswordReset(context.Background(), unknownEmail)

	// Then
	if knownErr != nil || unknownErr != nil || known.Message != unknown.Message {
		t.Fatalf("reset responses = %#v, %v; %#v, %v", known, knownErr, unknown, unknownErr)
	}
	fakeMailer.SetError(errors.New("smtp down"))
	failed, err := service.RequestPasswordReset(context.Background(), email)
	if !errors.Is(err, auth.ErrResetUnavailable) || failed.Message != known.Message {
		t.Fatalf("mail failure response = %#v, %v", failed, err)
	}
}
