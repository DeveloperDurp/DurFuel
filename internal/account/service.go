// Package account coordinates the application-level account lifecycle.
package account

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"gitlab.com/fueltracker/fueltracker/internal/auth"
	"gitlab.com/fueltracker/fueltracker/internal/mail"
)

var (
	// ErrEmailUnavailable identifies an already registered normalized email.
	ErrEmailUnavailable = errors.New("email unavailable")
	// ErrInvalidCredentials identifies credentials that cannot authenticate.
	ErrInvalidCredentials = errors.New("invalid credentials")
	// ErrUnverified identifies an account awaiting email verification.
	ErrUnverified = errors.New("email not verified")
	// ErrTokenInvalid identifies an expired, consumed, or wrong-purpose token.
	ErrTokenInvalid = errors.New("invalid account token")
	// ErrThrottled identifies an account operation rejected by its quota.
	ErrThrottled = errors.New("request throttled")
	// ErrMailUnavailable identifies a delivery failure after durable persistence.
	ErrMailUnavailable = errors.New("account mail unavailable")
	// ErrAccountUnavailable identifies an unavailable account dependency.
	ErrAccountUnavailable = errors.New("account unavailable")
)

// Service coordinates account persistence, credentials, sessions, mail, and audit.
//
//nolint:govet // dependency fields stay grouped by lifecycle responsibility.
type Service struct {
	users                UserRepository
	sessions             auth.SessionService
	sessionRepo          SessionRepository
	tokens               auth.TokenService
	mailer               mail.Sender
	throttle             Throttler
	audit                Auditor
	lifecycle            PasswordLifecycle
	verification         VerificationLifecycle
	clock                auth.Clock
	password             auth.PasswordHasher
	verificationLifetime time.Duration
	resetLifetime        time.Duration
	sessionLifetime      time.Duration
	verificationURL      func(string) string
	resetURL             func(string) string
}

// NewService constructs an account service from explicit dependencies.
func NewService(config Config) Service {
	return Service{
		users:    config.Users,
		sessions: auth.NewSessionService(config.Sessions, config.Clock), sessionRepo: config.Sessions,
		tokens: auth.NewTokenService(config.Tokens, config.Clock), mailer: config.Mailer, throttle: config.Throttle,
		audit: config.Audit, lifecycle: config.Lifecycle, clock: config.Clock, password: config.Password,
		verification:         config.Verification,
		verificationLifetime: config.VerificationLifetime, resetLifetime: config.ResetLifetime,
		sessionLifetime: config.SessionLifetime, verificationURL: config.VerificationURL,
		resetURL: config.ResetURL,
	}
}

// Register durably creates an account and verification token before sending mail.
func (s Service) Register(ctx context.Context, input RegisterInput) (RegisterOutcome, error) {
	email, err := auth.NewEmail(input.Email)
	if err != nil {
		return RegisterOutcome{}, err
	}
	if !s.allowed(ctx, "signup:"+email.String()) {
		return RegisterOutcome{}, ErrThrottled
	}
	if _, err = s.users.GetByEmail(ctx, email); err == nil {
		return RegisterOutcome{}, ErrEmailUnavailable
	}
	if !errors.Is(err, auth.ErrUserNotFound) {
		return RegisterOutcome{}, fmt.Errorf("check email: %w", err)
	}
	hash, err := s.password.Hash(input.Password)
	if err != nil {
		return RegisterOutcome{}, err
	}
	user := User{ID: auth.UserID(uuid.NewString()), Email: email, Password: hash}
	secret, token, err := verificationToken(user.ID, s.clock.Now().Add(s.verificationLifetime))
	if err != nil {
		return RegisterOutcome{}, err
	}
	transactional, ok := s.users.(TransactionalUserRepository)
	if !ok {
		return RegisterOutcome{}, ErrAccountUnavailable
	}
	if err = transactional.CreateWithVerification(ctx, user, token); err != nil {
		return RegisterOutcome{}, fmt.Errorf("create account transaction: %w", err)
	}
	if s.verificationURL == nil {
		return RegisterOutcome{}, ErrMailUnavailable
	}
	message := mail.EmailVerification(mail.LinkData{Email: email.String(), Link: s.verificationURL(secret)})
	if err = s.mailer.Send(ctx, message); err != nil {
		return RegisterOutcome{}, fmt.Errorf("%w: %w", ErrMailUnavailable, err)
	}
	if err = s.record(ctx, user.ID, ActionSignup); err != nil {
		return RegisterOutcome{}, err
	}
	return RegisterOutcome{UserID: user.ID, Email: email}, nil
}

// VerifyEmail atomically consumes a verification token and persists account state.
func (s Service) VerifyEmail(ctx context.Context, secret string) (auth.UserID, error) {
	if s.verification != nil {
		event := AuditEvent{ID: uuid.New(), Action: ActionVerify, OccurredAt: s.clock.Now()}
		return s.verification.ConsumeAndVerify(ctx, VerificationAttempt{
			Digest: verificationDigest(secret), At: s.clock.Now(), Audit: event,
		})
	}
	record, err := s.tokens.Consume(ctx, secret)
	if err != nil || record.Kind != auth.TokenEmailVerification {
		return "", ErrTokenInvalid
	}
	userID := auth.UserID(record.Subject)
	if err = s.users.SetVerified(ctx, userID); err != nil {
		return "", fmt.Errorf("verify account: %w", err)
	}
	if err = s.record(ctx, userID, ActionVerify); err != nil {
		return "", err
	}
	return userID, nil
}

// Login authenticates an account and creates or rotates its server-side session.
func (s Service) Login(ctx context.Context, input LoginInput) (LoginOutcome, error) {
	email, err := auth.NewEmail(input.Email)
	if err != nil {
		return LoginOutcome{}, ErrInvalidCredentials
	}
	if !s.allowed(ctx, "login:"+email.String()) {
		return LoginOutcome{}, ErrThrottled
	}
	user, err := s.users.GetByEmail(ctx, email)
	if err != nil || !user.Verified || !s.password.Verify(user.Password, input.Password) {
		return LoginOutcome{}, ErrInvalidCredentials
	}
	var session auth.Session
	if input.Session == "" {
		session, err = s.sessions.Create(ctx, auth.Principal{UserID: user.ID}, s.sessionLifetime)
	} else {
		session, err = s.sessions.Rotate(ctx, input.Session)
	}
	if err != nil {
		return LoginOutcome{}, err
	}
	if err = s.record(ctx, user.ID, ActionLogin); err != nil {
		return LoginOutcome{}, err
	}
	return LoginOutcome{UserID: user.ID, Session: session}, nil
}

// RequestPasswordReset returns the same response for known and unknown emails.
func (s Service) RequestPasswordReset(ctx context.Context, rawEmail string) (ResetResponse, error) {
	response := ResetResponse{Message: resetMessage}
	email, err := auth.NewEmail(rawEmail)
	if err != nil {
		return response, err
	}
	if !s.allowed(ctx, "reset:"+email.String()) {
		return response, ErrThrottled
	}
	user, err := s.users.GetByEmail(ctx, email)
	if errors.Is(err, auth.ErrUserNotFound) {
		return response, nil
	}
	if err != nil {
		return response, fmt.Errorf("%w: load account: %w", ErrAccountUnavailable, err)
	}
	secret, err := s.tokens.Issue(ctx, auth.TokenPasswordReset, string(user.ID), s.resetLifetime)
	if err != nil {
		return response, fmt.Errorf("%w: issue reset: %w", ErrAccountUnavailable, err)
	}
	if s.resetURL == nil {
		return response, ErrMailUnavailable
	}
	message := mail.PasswordReset(mail.LinkData{Email: email.String(), Link: s.resetURL(secret)})
	if err = s.mailer.Send(ctx, message); err != nil {
		return response, fmt.Errorf("%w: %w", ErrMailUnavailable, err)
	}
	return response, nil
}

// ResetPassword consumes a reset token and invalidates all existing sessions.
func (s Service) ResetPassword(ctx context.Context, input ResetPasswordInput) (auth.UserID, error) {
	record, err := s.tokens.Consume(ctx, input.Token)
	if err != nil || record.Kind != auth.TokenPasswordReset {
		return "", ErrTokenInvalid
	}
	return s.replacePassword(ctx, auth.UserID(record.Subject), input.Password, ActionPasswordReset)
}

// ChangePassword verifies the current password and issues a fresh session.
func (s Service) ChangePassword(ctx context.Context, input ChangePasswordInput) (auth.Session, error) {
	principal, err := s.sessions.Authenticate(ctx, input.Session)
	if err != nil {
		return auth.Session{}, auth.ErrSessionUnavailable
	}
	user, err := s.users.GetByID(ctx, principal.UserID)
	if err != nil || !s.password.Verify(user.Password, input.CurrentPassword) {
		return auth.Session{}, ErrInvalidCredentials
	}
	if _, err = s.replacePassword(ctx, principal.UserID, input.NewPassword, ActionPasswordChange); err != nil {
		return auth.Session{}, err
	}
	return s.sessions.Create(ctx, principal, s.sessionLifetime)
}

// Logout revokes one session and records the account action.
func (s Service) Logout(ctx context.Context, secret string) error {
	principal, err := s.sessions.Authenticate(ctx, secret)
	if err != nil {
		return auth.ErrSessionUnavailable
	}
	if err = s.sessions.Logout(ctx, secret); err != nil {
		return err
	}
	return s.record(ctx, principal.UserID, ActionLogout)
}

// CurrentUser returns the authenticated user's public account record.
func (s Service) CurrentUser(ctx context.Context, userID auth.UserID) (User, error) {
	return s.users.GetByID(ctx, userID)
}

// LogoutAll revokes every session belonging to the account.
func (s Service) LogoutAll(ctx context.Context, userID auth.UserID) error {
	if err := s.sessionRepo.RevokeAll(ctx, userID, s.clock.Now()); err != nil {
		return err
	}
	return s.record(ctx, userID, ActionLogoutAll)
}

// Sessions lists server-side sessions without returning their secrets or hashes.
func (s Service) Sessions(ctx context.Context, userID auth.UserID) ([]Session, error) {
	return s.sessionRepo.List(ctx, userID, s.clock.Now())
}

// AuthenticateSession validates a browser session and returns its principal.
func (s Service) AuthenticateSession(ctx context.Context, secret string) (auth.Principal, error) {
	return s.sessions.Authenticate(ctx, secret)
}

// Authenticate validates a browser session and returns its principal.
func (s Service) Authenticate(ctx context.Context, secret string) (auth.Principal, error) {
	return s.AuthenticateSession(ctx, secret)
}

// RevokeSession revokes one owner-scoped browser session.
func (s Service) RevokeSession(ctx context.Context, sessionID string, userID auth.UserID) error {
	id, err := uuid.Parse(sessionID)
	if err != nil {
		return auth.ErrSessionUnavailable
	}
	revoker, ok := s.sessionRepo.(OwnedSessionRevoker)
	if !ok {
		return auth.ErrSessionUnavailable
	}
	return revoker.RevokeOwned(ctx, userID, id, s.clock.Now())
}

func (s Service) replacePassword(
	ctx context.Context, userID auth.UserID, raw string, action string,
) (auth.UserID, error) {
	hash, err := s.password.Hash(raw)
	if err != nil {
		return "", err
	}
	if s.lifecycle != nil {
		event := AuditEvent{ID: uuid.New(), OccurredAt: s.clock.Now(), UserID: &userID, Action: action}
		if err = s.lifecycle.ReplacePasswordAndRevokeSessions(ctx, PasswordReplacement{
			UserID: userID, Hash: hash, At: s.clock.Now(), Audit: event,
		}); err != nil {
			return "", err
		}
		return userID, nil
	}
	if err = s.users.UpdatePassword(ctx, userID, hash); err != nil {
		return "", err
	}
	if err = s.sessionRepo.RevokeAll(ctx, userID, s.clock.Now()); err != nil {
		return "", err
	}
	if err = s.record(ctx, userID, action); err != nil {
		return "", err
	}
	return userID, nil
}

func (s Service) allowed(ctx context.Context, subject string) bool {
	if s.throttle == nil {
		return true
	}
	allowed, err := s.throttle.Allow(ctx, subject, s.clock.Now())
	return err == nil && allowed
}

func (s Service) record(ctx context.Context, userID auth.UserID, action string) error {
	if s.audit == nil {
		return nil
	}
	event := AuditEvent{ID: uuid.New(), UserID: &userID, Action: action, OccurredAt: s.clock.Now()}
	return s.audit.Record(ctx, event)
}
