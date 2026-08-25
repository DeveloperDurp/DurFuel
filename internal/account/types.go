package account

import (
	"context"
	"time"

	"github.com/google/uuid"

	"gitlab.com/fueltracker/fueltracker/internal/auth"
	"gitlab.com/fueltracker/fueltracker/internal/mail"
)

// User is the account projection required by lifecycle services.
type User struct {
	ID       auth.UserID
	Email    auth.Email
	Password auth.PasswordHash
	Verified bool
}

// UserRepository persists normalized account identity and credentials.
type UserRepository interface {
	Create(context.Context, User) error
	GetByEmail(context.Context, auth.Email) (User, error)
	GetByID(context.Context, auth.UserID) (User, error)
	SetVerified(context.Context, auth.UserID) error
	UpdatePassword(context.Context, auth.UserID, auth.PasswordHash) error
}

// TransactionalUserRepository atomically persists a user and verification token.
type TransactionalUserRepository interface {
	UserRepository
	CreateWithVerification(context.Context, User, auth.TokenRecord) error
}

// SessionRepository persists digest-only server sessions and owner operations.
type SessionRepository interface {
	auth.SessionStore
	RevokeAll(context.Context, auth.UserID, time.Time) error
	List(context.Context, auth.UserID, time.Time) ([]Session, error)
}

// OwnedSessionRevoker is the optional owner-scoped browser session mutation.
type OwnedSessionRevoker interface {
	RevokeOwned(context.Context, auth.UserID, uuid.UUID, time.Time) error
}

// Session is the non-secret session listing projection.
//
//nolint:govet // listing fields mirror the public session projection.
type Session struct {
	ID        uuid.UUID
	ExpiresAt time.Time
	CreatedAt time.Time
	RevokedAt *time.Time
}

// TokenRepository persists digest-only one-time tokens.
type TokenRepository interface {
	auth.TokenStore
}

// Throttler applies a durable account operation quota.
type Throttler interface {
	Allow(context.Context, string, time.Time) (bool, error)
}

// Auditor persists redaction-safe account actions.
type Auditor interface {
	Record(context.Context, AuditEvent) error
}

// PasswordLifecycle atomically updates a password, revokes sessions, and audits.
type PasswordLifecycle interface {
	ReplacePasswordAndRevokeSessions(context.Context, PasswordReplacement) error
}

// VerificationLifecycle atomically consumes a token, verifies an account, and audits.
type VerificationLifecycle interface {
	ConsumeAndVerify(context.Context, VerificationAttempt) (auth.UserID, error)
}

// PasswordReplacement is the atomic password/session/audit mutation input.
//
//nolint:govet // fields mirror the atomic password lifecycle boundary.
type PasswordReplacement struct {
	UserID auth.UserID
	Hash   auth.PasswordHash
	At     time.Time
	Audit  AuditEvent
}

// VerificationAttempt is the atomic verification token/account mutation input.
//
//nolint:govet // fields mirror the atomic verification lifecycle boundary.
type VerificationAttempt struct {
	Digest [32]byte
	At     time.Time
	Audit  AuditEvent
}

// Repositories is the concrete store seam used to construct a Service.
type Repositories struct {
	Users        UserRepository
	Sessions     SessionRepository
	Tokens       TokenRepository
	Throttle     Throttler
	Audit        Auditor
	Lifecycle    PasswordLifecycle
	Verification VerificationLifecycle
}

// AuditEvent contains only identifiers and an action, never credentials or tokens.
//
//nolint:govet // event fields mirror the redaction-safe audit contract.
type AuditEvent struct {
	OccurredAt time.Time
	ID         uuid.UUID
	UserID     *auth.UserID
	Action     string
	EntityID   *uuid.UUID
}

const (
	// ActionSignup records account creation.
	ActionSignup = "signup"
	// ActionVerify records email verification.
	ActionVerify = "email_verify"
	// ActionLogin records successful authentication.
	ActionLogin = "login"
	// ActionLogout records one-session revocation.
	ActionLogout = "logout"
	// ActionLogoutAll records account-wide session revocation.
	ActionLogoutAll = "logout_all"
	// ActionPasswordChange records an authenticated password change.
	ActionPasswordChange = "password_change"
	// ActionPasswordReset records a reset-token password change.
	ActionPasswordReset = "password_reset"
)

// Config supplies account service dependencies and policy durations.
//
//nolint:govet // configuration fields are grouped by dependency and policy.
type Config struct {
	Users        UserRepository
	Sessions     SessionRepository
	Tokens       TokenRepository
	Mailer       mail.Sender
	Throttle     Throttler
	Audit        Auditor
	Lifecycle    PasswordLifecycle
	Verification VerificationLifecycle
	Clock        auth.Clock
	Password     auth.PasswordHasher

	VerificationLifetime time.Duration
	ResetLifetime        time.Duration
	SessionLifetime      time.Duration
	VerificationURL      func(string) string
	ResetURL             func(string) string
}

// RegisterInput contains public registration fields.
type RegisterInput struct {
	Email    string
	Password string
}

// RegisterOutcome identifies a newly persisted account.
type RegisterOutcome struct {
	UserID auth.UserID
	Email  auth.Email
}

// LoginInput contains login credentials and an optional session to rotate.
type LoginInput struct {
	Email    string
	Password string
	Session  string
}

// LoginOutcome contains the principal and newly issued session.
type LoginOutcome struct {
	UserID  auth.UserID
	Session auth.Session
}

// ResetPasswordInput contains a one-time reset token and replacement password.
type ResetPasswordInput struct {
	Token    string
	Password string
}

// ChangePasswordInput contains a session and password replacement fields.
type ChangePasswordInput struct {
	Session         string
	CurrentPassword string
	NewPassword     string
}

// ResetResponse is intentionally identical for known and unknown emails.
type ResetResponse struct{ Message string }

const resetMessage = "If an account matches that email, a reset link will be sent."
