package account_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"gitlab.com/fueltracker/fueltracker/internal/account"
	"gitlab.com/fueltracker/fueltracker/internal/auth"
)

func TestLogin_issues_session_for_authenticated_account_with_foreign_or_stale_cookie(t *testing.T) {
	deps := newDependencies(t)
	service := account.NewService(deps.config())
	ctx := t.Context()
	register := func(email string) auth.UserID {
		t.Helper()
		user, err := service.Register(ctx, account.RegisterInput{Email: email, Password: "password"})
		require.NoError(t, err)
		messages := deps.mail.Messages()
		_, err = service.VerifyEmail(ctx, tokenFromMessage(t, messages[len(messages)-1], "verify?token="))
		require.NoError(t, err)
		return user.UserID
	}
	register("a@example.com")
	id := register("b@example.com")
	first, err := service.Login(ctx, account.LoginInput{Email: "a@example.com", Password: "password"})
	require.NoError(t, err)
	for range 2 {
		login, loginErr := service.Login(ctx, account.LoginInput{Email: "b@example.com", Password: "password", Session: first.Session.Secret})
		require.NoError(t, loginErr)
		principal, authErr := service.Authenticate(ctx, login.Session.Secret)
		require.NoError(t, authErr)
		require.Equal(t, id, principal.UserID)
		require.Equal(t, id, login.UserID)
		_, authErr = service.Authenticate(ctx, first.Session.Secret)
		require.ErrorIs(t, authErr, auth.ErrSessionUnavailable)
	}
}

func TestAccount_reset_preserves_verification_and_invalid_password_tokens(t *testing.T) {
	deps := newDependencies(t)
	service := account.NewService(deps.config())
	ctx := t.Context()
	user, err := service.Register(ctx, account.RegisterInput{Email: "reset@example.com", Password: "old"})
	require.NoError(t, err)
	token := tokenFromMessage(t, deps.mail.Messages()[0], "verify?token=")
	_, err = service.ResetPassword(ctx, account.ResetPasswordInput{Token: token, Password: "wrong-purpose"})
	require.ErrorIs(t, err, account.ErrTokenInvalid)
	id, err := service.VerifyEmail(ctx, token)
	require.NoError(t, err)
	require.Equal(t, user.UserID, id)
	_, err = service.RequestPasswordReset(ctx, user.Email.String())
	require.NoError(t, err)
	reset := tokenFromMessage(t, deps.mail.Messages()[1], "reset?token=")
	_, err = service.ResetPassword(ctx, account.ResetPasswordInput{Token: reset})
	require.ErrorIs(t, err, auth.ErrInvalidPasswordHash)
	_, err = service.ResetPassword(ctx, account.ResetPasswordInput{Token: reset, Password: "new"})
	require.NoError(t, err)
}

func TestAccount_requires_atomic_lifecycles(t *testing.T) {
	cfg := newDependencies(t).config()
	cfg.Lifecycle = nil
	cfg.Verification = nil
	service := account.NewService(cfg)
	_, err := service.VerifyEmail(t.Context(), "secret")
	require.ErrorIs(t, err, account.ErrAccountUnavailable)
	_, err = service.ResetPassword(t.Context(), account.ResetPasswordInput{Token: "secret", Password: "new"})
	require.ErrorIs(t, err, account.ErrAccountUnavailable)
}

func TestResetPassword_checks_token_before_hashing(t *testing.T) {
	cfg := newDependencies(t).config()
	// The zero hasher returns ErrInvalidPasswordHash if ResetPassword calls it.
	cfg.Password = auth.PasswordHasher{}
	_, err := account.NewService(cfg).ResetPassword(t.Context(), account.ResetPasswordInput{Token: "unknown", Password: "valid-password"})
	require.ErrorIs(t, err, account.ErrTokenInvalid)
}
