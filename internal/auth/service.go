package auth

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gitlab.com/fueltracker/fueltracker/internal/mail"
)

var (
	// ErrInvalidCredentials identifies a failed login without revealing why.
	ErrInvalidCredentials = errors.New("invalid credentials")
	// ErrResetUnavailable identifies an internal reset delivery failure.
	ErrResetUnavailable = errors.New("password reset unavailable")
	// ErrUserNotFound identifies an absent user record.
	ErrUserNotFound = errors.New("user not found")
)

// UserRecord is the auth projection persisted by the user store.
type UserRecord struct {
	ID           UserID
	Email        Email
	PasswordHash PasswordHash
}

// UserStore loads users by normalized email.
type UserStore interface {
	GetByEmail(context.Context, Email) (UserRecord, error)
}

// ServiceConfig supplies the auth service dependencies.
type ServiceConfig struct {
	Users         UserStore
	Sessions      SessionService
	Tokens        TokenService
	Mailer        mail.Sender
	ResetURL      func(string) string
	Password      PasswordHasher
	ResetLifetime time.Duration
}

// Service coordinates login and enumeration-safe reset requests.
type Service struct {
	users         UserStore
	sessions      SessionService
	tokens        TokenService
	mailer        mail.Sender
	resetURL      func(string) string
	password      PasswordHasher
	resetLifetime time.Duration
}

// NewService constructs the auth application service.
func NewService(config ServiceConfig) Service {
	return Service{
		users: config.Users, sessions: config.Sessions, tokens: config.Tokens,
		password: config.Password, mailer: config.Mailer,
		resetLifetime: config.ResetLifetime, resetURL: config.ResetURL,
	}
}

// Login authenticates a user and creates a server-side session.
func (s Service) Login(ctx context.Context, email Email, password string, lifetime time.Duration) (Session, error) {
	user, err := s.users.GetByEmail(ctx, email)
	if err != nil || !s.password.Verify(user.PasswordHash, password) {
		return Session{}, ErrInvalidCredentials
	}
	return s.sessions.Create(ctx, Principal{UserID: user.ID}, lifetime)
}

// ResetResponse is the enumeration-safe reset response.
type ResetResponse struct{ Message string }

const resetMessage = "If an account matches that email, a reset link will be sent."

// RequestPasswordReset always returns the same public response for unknown users.
func (s Service) RequestPasswordReset(ctx context.Context, email Email) (ResetResponse, error) {
	response := ResetResponse{Message: resetMessage}
	user, err := s.users.GetByEmail(ctx, email)
	if err != nil {
		if errors.Is(err, ErrUserNotFound) {
			return response, nil
		}
		return response, fmt.Errorf("%w: load user: %w", ErrResetUnavailable, err)
	}
	secret, err := s.tokens.Issue(ctx, TokenPasswordReset, string(user.ID), s.resetLifetime)
	if err != nil {
		return response, fmt.Errorf("%w: issue reset token: %w", ErrResetUnavailable, err)
	}
	if s.resetURL == nil {
		return response, ErrResetUnavailable
	}
	message := mail.PasswordReset(mail.LinkData{Email: user.Email.String(), Link: s.resetURL(secret)})
	mailErr := s.mailer.Send(ctx, message)
	if mailErr != nil {
		return response, fmt.Errorf("%w: send reset mail: %w", ErrResetUnavailable, mailErr)
	}
	return response, nil
}
