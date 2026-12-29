package account_test

import (
	"context"
	"sync"
	"time"

	"github.com/google/uuid"

	"gitlab.com/fueltracker/fueltracker/internal/account"
	"gitlab.com/fueltracker/fueltracker/internal/auth"
	"gitlab.com/fueltracker/fueltracker/internal/auth/authtest"
)

type fakeUsers struct {
	users               map[auth.UserID]account.User
	tokens              *authtest.Tokens
	mu                  sync.Mutex
	committedBeforeMail bool
}

func newFakeUsers() *fakeUsers { return &fakeUsers{users: make(map[auth.UserID]account.User)} }
func (f *fakeUsers) CreateWithVerification(ctx context.Context, user account.User, token auth.TokenRecord) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, existing := range f.users {
		if existing.Email == user.Email {
			return account.ErrEmailUnavailable
		}
	}
	if err := f.tokens.Put(ctx, token); err != nil {
		return err
	}
	f.users[user.ID] = user
	return nil
}

func (f *fakeUsers) GetByEmail(_ context.Context, email auth.Email) (account.User, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, user := range f.users {
		if user.Email == email {
			return user, nil
		}
	}
	return account.User{}, auth.ErrUserNotFound
}

func (f *fakeUsers) GetByID(_ context.Context, id auth.UserID) (account.User, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	user, ok := f.users[id]
	if !ok {
		return account.User{}, auth.ErrUserNotFound
	}
	return user, nil
}

type fakeSessions struct {
	*authtest.Sessions
	users *fakeUsers
}

func (f *fakeSessions) WithLogin(_ context.Context, user account.User, issue func(auth.SessionStore) error) error {
	f.users.mu.Lock()
	defer f.users.mu.Unlock()
	current := f.users.users[user.ID]
	if !current.Verified || current.Password != user.Password {
		return account.ErrInvalidCredentials
	}
	return issue(f.Sessions)
}

func (*fakeSessions) List(context.Context, auth.UserID, time.Time) ([]account.Session, error) {
	return []account.Session{}, nil
}

func (*fakeSessions) RevokeOwned(context.Context, auth.UserID, uuid.UUID, time.Time) error {
	return auth.ErrSessionUnavailable
}

func (d *dependencies) ConsumeAndVerify(ctx context.Context, a account.VerificationAttempt) (auth.UserID, error) {
	return d.consume(ctx, a, auth.TokenEmailVerification, auth.PasswordHash{})
}

func (d *dependencies) CheckPasswordReset(_ context.Context, digest [32]byte, now time.Time) error {
	if !d.tokens.LiveFor(digest, now, auth.TokenPasswordReset) {
		return account.ErrTokenInvalid
	}
	return nil
}

func (d *dependencies) ConsumeAndReset(ctx context.Context, a account.VerificationAttempt, hash auth.PasswordHash) (auth.UserID, error) {
	return d.consume(ctx, a, auth.TokenPasswordReset, hash)
}

func (d *dependencies) consume(ctx context.Context, a account.VerificationAttempt, kind auth.TokenKind, hash auth.PasswordHash) (auth.UserID, error) {
	d.users.mu.Lock()
	defer d.users.mu.Unlock()
	record, err := d.tokens.TakeFor(a.Digest, a.At, kind)
	if err != nil {
		return "", account.ErrTokenInvalid
	}
	id := auth.UserID(record.Subject)
	user := d.users.users[id]
	if kind == auth.TokenEmailVerification {
		user.Verified = true
	} else {
		user.Password = hash
		if err = d.sessions.RevokeAll(ctx, id, a.At); err != nil {
			return "", err
		}
	}
	d.users.users[id] = user
	return id, d.audit.Record(ctx, a.Audit)
}

type fakeThrottle struct {
	err     error
	allowed bool
}

func (f *fakeThrottle) Allow(context.Context, string, time.Time) (bool, error) {
	return f.allowed, f.err
}

type fakeAudit struct{ actions []string }

func (f *fakeAudit) Record(_ context.Context, event account.AuditEvent) error {
	f.actions = append(f.actions, event.Action)
	return nil
}
