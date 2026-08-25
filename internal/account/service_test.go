package account_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"gitlab.com/fueltracker/fueltracker/internal/account"
	"gitlab.com/fueltracker/fueltracker/internal/auth"
	"gitlab.com/fueltracker/fueltracker/internal/mail"
)

type testClock struct{ now time.Time }

func (c testClock) Now() time.Time { return c.now }

func TestAccount_registers_normalized_email_and_sends_after_commit(t *testing.T) {
	// Given
	deps := newDependencies(t)
	service := account.NewService(deps.config())

	// When
	outcome, err := service.Register(context.Background(), account.RegisterInput{
		Email: " Alice@Example.COM ", Password: "correct horse battery staple",
	})

	// Then
	require.NoError(t, err)
	require.Equal(t, "alice@example.com", outcome.Email.String())
	require.Len(t, deps.users.users, 1)
	require.Len(t, deps.mail.Messages(), 1)
	require.Equal(t, account.ActionSignup, deps.audit.actions[0])
}

func TestAccount_duplicate_signup_is_typed_and_does_not_send_mail(t *testing.T) {
	// Given
	deps := newDependencies(t)
	service := account.NewService(deps.config())
	_, err := service.Register(context.Background(), account.RegisterInput{Email: "a@example.com", Password: "password"})
	require.NoError(t, err)

	// When
	_, err = service.Register(context.Background(), account.RegisterInput{Email: " A@EXAMPLE.COM ", Password: "password"})

	// Then
	require.ErrorIs(t, err, account.ErrEmailUnavailable)
	require.Len(t, deps.mail.Messages(), 1)
}

func TestAccount_reset_is_enumeration_safe_and_invalidates_sessions(t *testing.T) {
	// Given
	deps := newDependencies(t)
	service := account.NewService(deps.config())
	registered, err := service.Register(context.Background(), account.RegisterInput{
		Email: "a@example.com", Password: "old-password",
	})
	require.NoError(t, err)
	verificationToken := tokenFromMessage(t, deps.mail.Messages()[0], "verify?token=")
	_, err = service.VerifyEmail(context.Background(), verificationToken)
	require.NoError(t, err)
	oldSession, err := service.Login(context.Background(), account.LoginInput{
		Email: registered.Email.String(), Password: "old-password",
	})
	require.NoError(t, err)
	known, err := service.RequestPasswordReset(context.Background(), " A@EXAMPLE.COM ")
	require.NoError(t, err)
	unknown, err := service.RequestPasswordReset(context.Background(), "missing@example.com")
	require.NoError(t, err)

	// When
	// Then
	require.Equal(t, known.Message, unknown.Message)
	resetToken := tokenFromMessage(t, deps.mail.Messages()[1], "reset?token=")
	_, err = service.ResetPassword(context.Background(), account.ResetPasswordInput{
		Token: resetToken, Password: "new-password",
	})
	require.NoError(t, err)
	_, err = deps.sessions.Authenticate(context.Background(), oldSession.Session.Secret)
	require.ErrorIs(t, err, auth.ErrSessionUnavailable)
}

func TestAccount_throttle_returns_typed_outcome_without_side_effects(t *testing.T) {
	// Given
	deps := newDependencies(t)
	deps.throttle.allowed = false
	service := account.NewService(deps.config())

	// When
	_, err := service.Register(context.Background(), account.RegisterInput{Email: "a@example.com", Password: "password"})

	// Then
	require.ErrorIs(t, err, account.ErrThrottled)
	require.Empty(t, deps.users.users)
	require.Empty(t, deps.mail.Messages())
}

func TestAccount_password_change_rotates_and_logout_all_revokes_sessions(t *testing.T) {
	// Given
	deps := newDependencies(t)
	service := account.NewService(deps.config())
	registered, err := service.Register(context.Background(), account.RegisterInput{
		Email: "a@example.com", Password: "old-password",
	})
	require.NoError(t, err)
	verificationToken := tokenFromMessage(t, deps.mail.Messages()[0], "verify?token=")
	_, err = service.VerifyEmail(context.Background(), verificationToken)
	require.NoError(t, err)
	first, err := service.Login(context.Background(), account.LoginInput{
		Email: registered.Email.String(), Password: "old-password",
	})
	require.NoError(t, err)
	second, err := service.Login(context.Background(), account.LoginInput{
		Email: registered.Email.String(), Password: "old-password",
	})
	require.NoError(t, err)

	// When
	rotated, err := service.ChangePassword(context.Background(), account.ChangePasswordInput{
		Session: first.Session.Secret, CurrentPassword: "old-password", NewPassword: "new-password",
	})
	require.NoError(t, err)
	require.NotEqual(t, first.Session.Secret, rotated.Secret)
	require.NoError(t, service.LogoutAll(context.Background(), registered.UserID))

	// Then
	_, err = deps.sessions.Authenticate(context.Background(), rotated.Secret)
	require.ErrorIs(t, err, auth.ErrSessionUnavailable)
	_, err = deps.sessions.Authenticate(context.Background(), second.Session.Secret)
	require.ErrorIs(t, err, auth.ErrSessionUnavailable)
}

func TestAccount_mail_failure_keeps_committed_signup_and_returns_typed_error(t *testing.T) {
	// Given
	deps := newDependencies(t)
	deps.mail.SetError(errors.New("smtp down"))
	service := account.NewService(deps.config())

	// When
	_, err := service.Register(context.Background(), account.RegisterInput{Email: "a@example.com", Password: "password"})

	// Then
	require.ErrorIs(t, err, account.ErrMailUnavailable)
	require.Len(t, deps.users.users, 1)
}

type dependencies struct {
	clock    testClock
	users    *fakeUsers
	sessions *fakeSessions
	tokens   *fakeTokens
	mail     *mail.Fake
	throttle *fakeThrottle
	audit    *fakeAudit
	hasher   auth.PasswordHasher
}

func newDependencies(t *testing.T) *dependencies {
	t.Helper()
	deps := &dependencies{
		clock: testClock{now: time.Unix(100, 0).UTC()}, users: newFakeUsers(),
		sessions: newFakeSessions(), tokens: newFakeTokens(), mail: mail.NewFake(),
		throttle: &fakeThrottle{allowed: true}, audit: &fakeAudit{},
		hasher: auth.NewPasswordHasher(auth.PasswordParameters{Memory: 8 * 1024, Iterations: 1, Parallelism: 1}),
	}
	deps.users.tokens = deps.tokens
	return deps
}

func (d *dependencies) config() account.Config {
	return account.Config{
		Users: d.users, Sessions: d.sessions, Tokens: d.tokens, Mailer: orderingMailer{users: d.users, delegate: d.mail},
		Throttle: d.throttle, Audit: d.audit, Clock: d.clock, Password: d.hasher,
		VerificationLifetime: time.Hour, ResetLifetime: time.Hour, SessionLifetime: time.Hour,
		VerificationURL: func(secret string) string { return "https://example.test/verify?token=" + secret },
		ResetURL:        func(secret string) string { return "https://example.test/reset?token=" + secret },
	}
}

type orderingMailer struct {
	users    *fakeUsers
	delegate *mail.Fake
}

func (m orderingMailer) Send(ctx context.Context, message mail.Message) error {
	m.users.mu.Lock()
	m.users.committedBeforeMail = len(m.users.users) == 1
	m.users.mu.Unlock()
	return m.delegate.Send(ctx, message)
}

func tokenFromMessage(t *testing.T, message mail.Message, marker string) string {
	t.Helper()
	parts := strings.Split(message.Text, marker)
	require.Len(t, parts, 2)
	return strings.TrimSpace(parts[1])
}
