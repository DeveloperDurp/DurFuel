package integration

import (
	"context"
	"crypto/sha256"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"gitlab.com/fueltracker/fueltracker/internal/account"
	"gitlab.com/fueltracker/fueltracker/internal/auth"
	"gitlab.com/fueltracker/fueltracker/internal/mail"
)

func TestAccount_postgres_persists_signup_and_rejects_normalized_duplicate(t *testing.T) {
	// Given
	f := newStoreFixture(t)
	clock := integrationClock{now: time.Unix(200, 0).UTC()}
	repositories := f.pool.AccountRepositories(clock)
	mailer := mail.NewFake()
	hasher := auth.NewPasswordHasher(auth.PasswordParameters{Memory: 8 * 1024, Iterations: 1, Parallelism: 1})
	service := newAccountService(repositories, clock, mailer, hasher)

	// When
	first, err := service.Register(context.Background(), account.RegisterInput{Email: " Real@Example.COM ", Password: "password"})
	require.NoError(t, err)
	_, duplicateErr := service.Register(context.Background(), account.RegisterInput{Email: "real@example.com", Password: "password"})

	// Then
	require.Equal(t, "real@example.com", first.Email.String())
	require.ErrorIs(t, duplicateErr, account.ErrEmailUnavailable)
	var count int
	require.NoError(t, f.pool.Pool().QueryRow(context.Background(), "SELECT count(*) FROM users WHERE email = $1", "real@example.com").Scan(&count))
	require.Equal(t, 1, count)
	require.Len(t, mailer.Messages(), 1)
}

func TestAccount_postgres_full_lifecycle_invalidates_sessions_and_audits_actions(t *testing.T) {
	// Given
	f := newStoreFixture(t)
	clock := integrationClock{now: time.Now().UTC().Add(time.Second).Truncate(time.Microsecond)}
	repositories := f.pool.AccountRepositories(clock)
	mailer := mail.NewFake()
	hasher := auth.NewPasswordHasher(auth.PasswordParameters{Memory: 8 * 1024, Iterations: 1, Parallelism: 1})
	service := newAccountService(repositories, clock, mailer, hasher)
	registered, err := service.Register(context.Background(), account.RegisterInput{Email: "lifecycle@example.com", Password: "old-password"})
	require.NoError(t, err)
	verification := tokenFromMessage(t, mailer.Messages()[0], "verify?token=")

	// When
	_, err = service.VerifyEmail(context.Background(), verification)
	require.NoError(t, err)
	login, err := service.Login(context.Background(), account.LoginInput{Email: registered.Email.String(), Password: "old-password"})
	require.NoError(t, err)
	resetResponse, err := service.RequestPasswordReset(context.Background(), registered.Email.String())
	require.NoError(t, err)
	reset := tokenFromMessage(t, mailer.Messages()[1], "reset?token=")
	_, err = service.ResetPassword(context.Background(), account.ResetPasswordInput{Token: reset, Password: "reset-password"})
	require.NoError(t, err)

	// Then
	require.Equal(t, "If an account matches that email, a reset link will be sent.", resetResponse.Message)
	_, err = repositories.Sessions.Get(context.Background(), digest(login.Session.Secret), clock.Now())
	require.ErrorIs(t, err, auth.ErrSessionUnavailable)
	secondLogin, err := service.Login(context.Background(), account.LoginInput{Email: registered.Email.String(), Password: "reset-password"})
	require.NoError(t, err)
	changed, err := service.ChangePassword(context.Background(), account.ChangePasswordInput{Session: secondLogin.Session.Secret, CurrentPassword: "reset-password", NewPassword: "changed-password"})
	require.NoError(t, err)
	require.NoError(t, service.Logout(context.Background(), changed.Secret))
	_, err = repositories.Sessions.Get(context.Background(), digest(changed.Secret), clock.Now())
	require.ErrorIs(t, err, auth.ErrSessionUnavailable)
	var auditCount int
	require.NoError(t, f.pool.Pool().QueryRow(context.Background(), "SELECT count(*) FROM audit_events WHERE user_id=$1 AND action IN ('signup','email_verify','login','password_reset','password_change','logout')", uuid.MustParse(string(registered.UserID))).Scan(&auditCount))
	require.Equal(t, 7, auditCount)
	var metadata []byte
	require.NoError(t, f.pool.Pool().QueryRow(context.Background(), "SELECT metadata FROM audit_events WHERE user_id=$1 ORDER BY occurred_at DESC LIMIT 1", uuid.MustParse(string(registered.UserID))).Scan(&metadata))
	require.NotContains(t, string(metadata), "password")
	require.NotContains(t, string(metadata), "token")
}

func TestAccount_postgres_concurrent_verification_consumes_token_once(t *testing.T) {
	// Given
	f := newStoreFixture(t)
	clock := integrationClock{now: time.Now().UTC().Add(time.Second).Truncate(time.Microsecond)}
	repositories := f.pool.AccountRepositories(clock)
	mailer := mail.NewFake()
	hasher := auth.NewPasswordHasher(auth.PasswordParameters{Memory: 8 * 1024, Iterations: 1, Parallelism: 1})
	service := newAccountService(repositories, clock, mailer, hasher)
	registered, err := service.Register(context.Background(), account.RegisterInput{Email: "concurrent@example.com", Password: "password"})
	require.NoError(t, err)
	verification := tokenFromMessage(t, mailer.Messages()[0], "verify?token=")

	// When
	var group sync.WaitGroup
	errorsSeen := make(chan error, 2)
	group.Add(2)
	for range 2 {
		go func() {
			defer group.Done()
			_, verifyErr := service.VerifyEmail(context.Background(), verification)
			errorsSeen <- verifyErr
		}()
	}
	group.Wait()
	close(errorsSeen)

	// Then
	var success, unavailable int
	for verifyErr := range errorsSeen {
		if verifyErr == nil {
			success++
			continue
		}
		if errors.Is(verifyErr, account.ErrTokenInvalid) {
			unavailable++
			continue
		}
		t.Fatalf("unexpected verification error: %v", verifyErr)
	}
	require.Equal(t, 1, success)
	require.Equal(t, 1, unavailable)
	loaded, err := repositories.Users.GetByEmail(context.Background(), registered.Email)
	require.NoError(t, err)
	require.True(t, loaded.Verified)
}

func TestAccount_postgres_reset_is_generic_for_unknown_expired_and_reused_tokens(t *testing.T) {
	// Given
	f := newStoreFixture(t)
	clock := integrationClock{now: time.Now().UTC().Add(time.Second).Truncate(time.Microsecond)}
	repositories := f.pool.AccountRepositories(clock)
	mailer := mail.NewFake()
	hasher := auth.NewPasswordHasher(auth.PasswordParameters{Memory: 8 * 1024, Iterations: 1, Parallelism: 1})
	service := newAccountService(repositories, clock, mailer, hasher)
	registered, err := service.Register(context.Background(), account.RegisterInput{Email: "reset@example.com", Password: "password"})
	require.NoError(t, err)
	known, err := service.RequestPasswordReset(context.Background(), registered.Email.String())
	require.NoError(t, err)
	unknown, err := service.RequestPasswordReset(context.Background(), "missing@example.com")
	require.NoError(t, err)
	reset := tokenFromMessage(t, mailer.Messages()[1], "reset?token=")
	_, err = service.RequestPasswordReset(context.Background(), registered.Email.String())
	require.NoError(t, err)
	secondReset := tokenFromMessage(t, mailer.Messages()[2], "reset?token=")

	// When
	_, err = service.ResetPassword(context.Background(), account.ResetPasswordInput{Token: reset, Password: "new-password"})
	require.NoError(t, err)
	_, reusedErr := service.ResetPassword(context.Background(), account.ResetPasswordInput{Token: reset, Password: "other-password"})
	expiredClock := integrationClock{now: clock.now.Add(2 * time.Hour)}
	expiredService := newAccountService(repositories, expiredClock, mailer, hasher)
	_, expiredErr := expiredService.ResetPassword(context.Background(), account.ResetPasswordInput{Token: secondReset, Password: "expired-password"})

	// Then
	require.Equal(t, known.Message, unknown.Message)
	require.ErrorIs(t, reusedErr, account.ErrTokenInvalid)
	require.ErrorIs(t, expiredErr, account.ErrTokenInvalid)
	require.NotContains(t, strings.ToLower(known.Message), registered.Email.String())
}

func TestAccount_postgres_mail_failure_preserves_retryable_unconsumed_token(t *testing.T) {
	// Given
	f := newStoreFixture(t)
	clock := integrationClock{now: time.Now().UTC().Add(time.Second).Truncate(time.Microsecond)}
	repositories := f.pool.AccountRepositories(clock)
	sender := &recordingSender{err: errors.New("smtp unavailable")}
	hasher := auth.NewPasswordHasher(auth.PasswordParameters{Memory: 8 * 1024, Iterations: 1, Parallelism: 1})
	service := newAccountService(repositories, clock, sender, hasher)

	// When
	_, err := service.Register(context.Background(), account.RegisterInput{Email: "mail-failure@example.com", Password: "password"})

	// Then
	require.ErrorIs(t, err, account.ErrMailUnavailable)
	var pending int
	require.NoError(t, f.pool.Pool().QueryRow(context.Background(), "SELECT count(*) FROM verification_tokens WHERE user_id=(SELECT id FROM users WHERE email=$1) AND consumed_at IS NULL", "mail-failure@example.com").Scan(&pending))
	require.Equal(t, 1, pending)
	require.Len(t, sender.messages, 1)
}

//nolint:govet // fake sender keeps captured messages beside its configured error.
type recordingSender struct {
	messages []mail.Message
	err      error
}

func (s *recordingSender) Send(_ context.Context, message mail.Message) error {
	s.messages = append(s.messages, message)
	return s.err
}

func newAccountService(repositories account.Repositories, clock integrationClock, mailer mail.Sender, hasher auth.PasswordHasher) account.Service {
	return account.NewService(account.Config{
		Users: repositories.Users, Sessions: repositories.Sessions, Tokens: repositories.Tokens,
		Throttle: repositories.Throttle, Audit: repositories.Audit, Lifecycle: repositories.Lifecycle,
		Verification: repositories.Verification, Mailer: mailer, Clock: clock, Password: hasher,
		VerificationLifetime: time.Hour, ResetLifetime: time.Hour, SessionLifetime: time.Hour,
		VerificationURL: func(secret string) string { return "https://test/verify?token=" + secret },
		ResetURL:        func(secret string) string { return "https://test/reset?token=" + secret },
	})
}

func tokenFromMessage(t *testing.T, message mail.Message, marker string) string {
	t.Helper()
	parts := strings.Split(message.Text, marker)
	require.Len(t, parts, 2)
	return strings.TrimSpace(parts[1])
}

func digest(secret string) [32]byte { return sha256.Sum256([]byte(secret)) }

type integrationClock struct{ now time.Time }

func (c integrationClock) Now() time.Time { return c.now }
