// Package account coordinates the application-level account lifecycle.
package account

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"gitlab.com/fueltracker/fueltracker/internal/auth"
	"gitlab.com/fueltracker/fueltracker/internal/clock"
	"gitlab.com/fueltracker/fueltracker/internal/mail"
)

var (
	// ErrEmailUnavailable identifies an already registered normalized email.
	ErrEmailUnavailable = errors.New("email unavailable")
	// ErrInvalidCredentials identifies credentials that cannot authenticate.
	ErrInvalidCredentials = errors.New("invalid credentials")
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
type Service struct {
	verificationURL      func(string) string
	resetURL             func(string) string
	users                UserRepository
	sessions             auth.SessionService
	sessionRepo          SessionRepository
	tokens               auth.TokenService
	mailer               mail.Sender
	throttle             Throttler
	audit                Auditor
	lifecycle            PasswordLifecycle
	verification         VerificationLifecycle
	clock                clock.Clock
	password             auth.PasswordHasher
	verificationLifetime time.Duration
	resetLifetime        time.Duration
	sessionLifetime      time.Duration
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
	if err = s.checkThrottle(ctx, "signup:"+email.String()); err != nil {
		return RegisterOutcome{}, err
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
	secret, token, err := auth.NewTokenRecord(
		auth.TokenEmailVerification, string(user.ID), s.clock.Now().Add(s.verificationLifetime),
	)
	if err != nil {
		return RegisterOutcome{}, err
	}
	if err = s.users.CreateWithVerification(ctx, user, token); err != nil {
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
	if s.verification == nil {
		return "", ErrAccountUnavailable
	}
	return s.verification.ConsumeAndVerify(ctx, s.attempt(sha256.Sum256([]byte(secret)), ActionVerify))
}

func (s Service) attempt(digest [32]byte, action string) VerificationAttempt {
	now := s.clock.Now()
	return VerificationAttempt{
		Digest: digest, At: now,
		Audit: AuditEvent{ID: uuid.New(), Action: action, OccurredAt: now},
	}
}

// Login authenticates an account and issues a fresh session for that account.
func (s Service) Login(ctx context.Context, input LoginInput) (LoginOutcome, error) {
	email, err := auth.NewEmail(input.Email)
	if err != nil {
		return LoginOutcome{}, ErrInvalidCredentials
	}
	if err = s.checkThrottle(ctx, "login:"+email.String()); err != nil {
		return LoginOutcome{}, err
	}
	user, err := s.users.GetByEmail(ctx, email)
	if err != nil || !user.Verified || !s.password.Verify(user.Password, input.Password) {
		return LoginOutcome{}, ErrInvalidCredentials
	}
	var session auth.Session
	err = s.sessionRepo.WithLogin(ctx, user, func(store auth.SessionStore) error {
		sessions := auth.NewSessionService(store, s.clock)
		if input.Session != "" {
			logoutErr := sessions.Logout(ctx, input.Session)
			if logoutErr != nil && !errors.Is(logoutErr, auth.ErrSessionUnavailable) {
				return logoutErr
			}
		}
		var createErr error
		session, createErr = sessions.Create(ctx, auth.Principal{UserID: user.ID}, s.sessionLifetime)
		return createErr
	})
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
	if err = s.checkThrottle(ctx, "reset:"+email.String()); err != nil {
		return response, err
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
	if s.lifecycle == nil {
		return "", ErrAccountUnavailable
	}
	// Reject invalid tokens before expensive hashing. The transaction must
	// still check purpose, expiry and single use again after hashing.
	digest := sha256.Sum256([]byte(input.Token))
	if err := s.lifecycle.CheckPasswordReset(ctx, digest, s.clock.Now()); err != nil {
		return "", err
	}
	hash, err := s.password.Hash(input.Password)
	if err != nil {
		return "", err
	}
	return s.lifecycle.ConsumeAndReset(ctx, s.attempt(digest, ActionPasswordReset), hash)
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

// Authenticate validates a browser session and returns its principal.
func (s Service) Authenticate(ctx context.Context, secret string) (auth.Principal, error) {
	return s.sessions.Authenticate(ctx, secret)
}

// RevokeSession revokes one owner-scoped browser session.
func (s Service) RevokeSession(ctx context.Context, sessionID string, userID auth.UserID) error {
	id, err := uuid.Parse(sessionID)
	if err != nil {
		return auth.ErrSessionUnavailable
	}
	return s.sessionRepo.RevokeOwned(ctx, userID, id, s.clock.Now())
}

func (s Service) checkThrottle(ctx context.Context, subject string) error {
	if s.throttle == nil {
		return nil
	}
	allowed, err := s.throttle.Allow(ctx, subject, s.clock.Now())
	if err != nil {
		return fmt.Errorf("%w: throttle: %w", ErrAccountUnavailable, err)
	}
	if !allowed {
		return ErrThrottled
	}
	return nil
}

func (s Service) record(ctx context.Context, userID auth.UserID, action string) error {
	if s.audit == nil {
		return nil
	}
	event := AuditEvent{ID: uuid.New(), UserID: &userID, Action: action, OccurredAt: s.clock.Now()}
	return s.audit.Record(ctx, event)
}
