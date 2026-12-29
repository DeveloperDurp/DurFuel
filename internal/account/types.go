package account

import (
	"context"
	"time"

	"github.com/google/uuid"

	"gitlab.com/fueltracker/fueltracker/internal/auth"
	"gitlab.com/fueltracker/fueltracker/internal/clock"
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
	CreateWithVerification(context.Context, User, auth.TokenRecord) error
	GetByEmail(context.Context, auth.Email) (User, error)
	GetByID(context.Context, auth.UserID) (User, error)
}

// SessionRepository persists digest-only server sessions and owner operations.
type SessionRepository interface {
	auth.SessionStore
	WithLogin(context.Context, User, func(auth.SessionStore) error) error
	RevokeAll(context.Context, auth.UserID, time.Time) error
	List(context.Context, auth.UserID, time.Time) ([]Session, error)
	RevokeOwned(context.Context, auth.UserID, uuid.UUID, time.Time) error
}

// Session is the non-secret session listing projection.
type Session struct {
	ExpiresAt time.Time
	CreatedAt time.Time
	RevokedAt *time.Time
	ID        uuid.UUID
}

// Throttler applies a durable account operation quota.
type Throttler interface {
	Allow(context.Context, string, time.Time) (bool, error)
}

// Auditor persists redaction-safe account actions.
type Auditor interface {
	Record(context.Context, AuditEvent) error
}

// PasswordLifecycle atomically consumes a reset token, updates a password, revokes sessions, and audits.
type PasswordLifecycle interface {
	CheckPasswordReset(context.Context, [32]byte, time.Time) error
	ConsumeAndReset(context.Context, VerificationAttempt, auth.PasswordHash) (auth.UserID, error)
}

// VerificationLifecycle atomically consumes a token, verifies an account, and audits.
type VerificationLifecycle interface {
	ConsumeAndVerify(context.Context, VerificationAttempt) (auth.UserID, error)
}

// PasswordReplacement is the atomic password/session/audit mutation input.
type PasswordReplacement struct {
	UserID auth.UserID
	Hash   auth.PasswordHash
	Audit  AuditEvent
	At     time.Time
}

// VerificationAttempt is the atomic verification token/account mutation input.
type VerificationAttempt struct {
	Audit  AuditEvent
	At     time.Time
	Digest [32]byte
}

// Repositories is the concrete store seam used to construct a Service.
type Repositories struct {
	Users        UserRepository
	Sessions     SessionRepository
	Tokens       auth.TokenStore
	Throttle     Throttler
	Audit        Auditor
	Lifecycle    PasswordLifecycle
	Verification VerificationLifecycle
}

// AuditEvent contains only identifiers and an action, never credentials or tokens.
type AuditEvent struct {
	OccurredAt time.Time
	UserID     *auth.UserID
	Action     string
	ID         uuid.UUID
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
	// ActionPasswordReset records a reset-token password change.
	ActionPasswordReset = "password_reset"
)

// Config supplies account service dependencies and policy durations.
type Config struct {
	VerificationURL func(string) string
	ResetURL        func(string) string
	Users           UserRepository
	Sessions        SessionRepository
	Tokens          auth.TokenStore
	Mailer          mail.Sender
	Throttle        Throttler
	Audit           Auditor
	Lifecycle       PasswordLifecycle
	Verification    VerificationLifecycle
	Clock           clock.Clock
	Password        auth.PasswordHasher

	VerificationLifetime time.Duration
	ResetLifetime        time.Duration
	SessionLifetime      time.Duration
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

// LoginInput contains login credentials and an optional previous session to revoke.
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

// ResetResponse is intentionally identical for known and unknown emails.
type ResetResponse struct{ Message string }

const resetMessage = "If an account matches that email, a reset link will be sent."
