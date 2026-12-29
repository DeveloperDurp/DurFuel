package integration

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"gitlab.com/fueltracker/fueltracker/internal/account"
	"gitlab.com/fueltracker/fueltracker/internal/auth"
	"gitlab.com/fueltracker/fueltracker/internal/clock"
	"gitlab.com/fueltracker/fueltracker/internal/mail"
)

func TestAccount_reset_rolls_back_on_wrong_purpose_invalid_password_and_audit_failure(t *testing.T) {
	f := newStoreFixture(t)
	ctx := t.Context()
	now := clock.System{}
	mailer := mail.NewFake()
	service := newAccountService(f.pool.AccountRepositories(), now, mailer, auth.NewPasswordHasher(auth.PasswordParameters{Memory: 8192, Iterations: 1, Parallelism: 1}))
	const email = "retry@example.com"
	user, err := service.Register(ctx, account.RegisterInput{Email: email, Password: "old"})
	require.NoError(t, err)
	verification := tokenFromMessage(t, mailer.Messages()[0], "verify?token=")
	_, err = service.ResetPassword(ctx, account.ResetPasswordInput{Token: verification, Password: "wrong-purpose"})
	require.ErrorIs(t, err, account.ErrTokenInvalid)
	_, err = service.VerifyEmail(ctx, verification)
	require.NoError(t, err)
	login, err := service.Login(ctx, account.LoginInput{Email: email, Password: "old"})
	require.NoError(t, err)
	_, err = service.RequestPasswordReset(ctx, email)
	require.NoError(t, err)
	input := account.ResetPasswordInput{Token: tokenFromMessage(t, mailer.Messages()[1], "reset?token=")}
	_, err = service.ResetPassword(ctx, input)
	require.ErrorIs(t, err, auth.ErrInvalidPasswordHash)
	input.Password = "new"
	_, err = f.pool.Pool().Exec(ctx, "ALTER TABLE audit_events ADD CONSTRAINT fail_reset CHECK (action <> 'password_reset')")
	require.NoError(t, err)
	_, err = service.ResetPassword(ctx, input)
	require.ErrorContains(t, err, "fail_reset")
	_, err = service.Authenticate(ctx, login.Session.Secret)
	require.NoError(t, err)
	_, err = service.Login(ctx, account.LoginInput{Email: email, Password: "old"})
	require.NoError(t, err)
	_, err = f.pool.Pool().Exec(ctx, "ALTER TABLE audit_events DROP CONSTRAINT fail_reset")
	require.NoError(t, err)
	id, err := service.ResetPassword(ctx, input)
	require.NoError(t, err)
	require.Equal(t, user.UserID, id)
	// A consumed token fails before even an invalid password reaches the hasher.
	input.Password = ""
	_, err = service.ResetPassword(ctx, input)
	require.ErrorIs(t, err, account.ErrTokenInvalid)
	_, err = service.Authenticate(ctx, login.Session.Secret)
	require.ErrorIs(t, err, auth.ErrSessionUnavailable)
}

type pausedLoginUsers struct {
	account.UserRepository
	read   chan<- struct{}
	resume <-chan struct{}
}

func (u pausedLoginUsers) GetByEmail(ctx context.Context, email auth.Email) (account.User, error) {
	user, err := u.UserRepository.GetByEmail(ctx, email)
	if err != nil {
		return account.User{}, err
	}
	u.read <- struct{}{}
	select {
	case <-u.resume:
		return user, nil
	case <-ctx.Done():
		return account.User{}, ctx.Err()
	}
}

func TestAccount_reset_prevents_inflight_login_with_old_password(t *testing.T) {
	f := newStoreFixture(t)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	now := clock.System{}
	mailer := mail.NewFake()
	hasher := auth.NewPasswordHasher(auth.PasswordParameters{Memory: 8192, Iterations: 1, Parallelism: 1})
	repos := f.pool.AccountRepositories()
	service := newAccountService(repos, now, mailer, hasher)
	const email = "overlap@example.com"
	user, err := service.Register(ctx, account.RegisterInput{Email: email, Password: "old"})
	require.NoError(t, err)
	_, err = service.VerifyEmail(ctx, tokenFromMessage(t, mailer.Messages()[0], "verify?token="))
	require.NoError(t, err)
	first, err := service.Login(ctx, account.LoginInput{Email: email, Password: "old"})
	require.NoError(t, err)
	_, err = service.RequestPasswordReset(ctx, email)
	require.NoError(t, err)
	token := tokenFromMessage(t, mailer.Messages()[1], "reset?token=")

	read, resume := make(chan struct{}, 2), make(chan struct{})
	repos.Users = pausedLoginUsers{repos.Users, read, resume}
	paused := newAccountService(repos, now, mailer, hasher)
	results := make(chan error, 2)
	for _, cookie := range []string{first.Session.Secret, ""} {
		go func() {
			_, loginErr := paused.Login(ctx, account.LoginInput{Email: email, Password: "old", Session: cookie})
			results <- loginErr
		}()
	}
	for range 2 {
		select {
		case <-read:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	_, err = service.ResetPassword(ctx, account.ResetPasswordInput{Token: token, Password: "new"})
	require.NoError(t, err)
	close(resume)
	for range 2 {
		require.ErrorIs(t, <-results, account.ErrInvalidCredentials)
	}
	var active int
	require.NoError(t, f.pool.Pool().QueryRow(ctx,
		"SELECT count(*) FROM sessions WHERE user_id=$1 AND revoked_at IS NULL", user.UserID).Scan(&active))
	require.Zero(t, active)

	// The revoked cookie must not prevent login with the new password.
	fresh, err := service.Login(ctx, account.LoginInput{Email: email, Password: "new", Session: first.Session.Secret})
	require.NoError(t, err)
	principal, err := service.Authenticate(ctx, fresh.Session.Secret)
	require.NoError(t, err)
	require.Equal(t, user.UserID, principal.UserID)
}
