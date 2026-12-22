package account_test

import (
	"context"
	"errors"
	"sync"
	"time"

	"gitlab.com/fueltracker/fueltracker/internal/account"
	"gitlab.com/fueltracker/fueltracker/internal/auth"
)

//nolint:govet // fake dependency layout is kept readable for test fixtures.
type fakeUsers struct {
	mu                  sync.Mutex
	users               map[auth.UserID]account.User
	tokens              *fakeTokens
	committedBeforeMail bool
}

func newFakeUsers() *fakeUsers { return &fakeUsers{users: make(map[auth.UserID]account.User)} }
func (f *fakeUsers) Create(_ context.Context, user account.User) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, existing := range f.users {
		if existing.Email == user.Email {
			return account.ErrEmailUnavailable
		}
	}
	f.users[user.ID] = user
	return nil
}

func (f *fakeUsers) CreateWithVerification(ctx context.Context, user account.User, token auth.TokenRecord) error {
	if err := f.Create(ctx, user); err != nil {
		return err
	}
	return f.tokens.Put(ctx, token)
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

func (f *fakeUsers) SetVerified(_ context.Context, id auth.UserID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	user, ok := f.users[id]
	if !ok || user.Verified {
		return errors.New("already verified or absent")
	}
	user.Verified = true
	f.users[id] = user
	return nil
}

func (f *fakeUsers) UpdatePassword(_ context.Context, id auth.UserID, password auth.PasswordHash) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	user, ok := f.users[id]
	if !ok {
		return auth.ErrUserNotFound
	}
	user.Password = password
	f.users[id] = user
	return nil
}

//nolint:govet // fake dependency layout is kept readable for test fixtures.
type fakeSessions struct {
	mu      sync.Mutex
	records map[[32]byte]auth.SessionRecord
}

func newFakeSessions() *fakeSessions {
	return &fakeSessions{records: make(map[[32]byte]auth.SessionRecord)}
}

func (f *fakeSessions) Put(_ context.Context, record auth.SessionRecord) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.records[record.Digest] = record
	return nil
}

func (f *fakeSessions) Get(_ context.Context, digest [32]byte, now time.Time) (auth.SessionRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	record, ok := f.records[digest]
	if !ok || record.RevokedAt != nil || !now.Before(record.ExpiresAt) {
		return auth.SessionRecord{}, auth.ErrSessionUnavailable
	}
	return record, nil
}

func (f *fakeSessions) Revoke(_ context.Context, digest [32]byte, now time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	record, ok := f.records[digest]
	if !ok {
		return auth.ErrSessionUnavailable
	}
	record.RevokedAt = &now
	f.records[digest] = record
	return nil
}

func (f *fakeSessions) Rotate(
	_ context.Context, oldDigest, newDigest [32]byte, now time.Time,
) (auth.SessionRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	old, ok := f.records[oldDigest]
	if !ok || old.RevokedAt != nil || !now.Before(old.ExpiresAt) {
		return auth.SessionRecord{}, auth.ErrSessionUnavailable
	}
	old.RevokedAt = &now
	f.records[oldDigest] = old
	replacement := auth.SessionRecord{Digest: newDigest, Principal: old.Principal, ExpiresAt: old.ExpiresAt}
	f.records[newDigest] = replacement
	return replacement, nil
}

func (f *fakeSessions) RevokeAll(_ context.Context, userID auth.UserID, now time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for digest, record := range f.records {
		if record.Principal.UserID == userID {
			record.RevokedAt = &now
			f.records[digest] = record
		}
	}
	return nil
}

func (f *fakeSessions) List(_ context.Context, _ auth.UserID, _ time.Time) ([]account.Session, error) {
	return []account.Session{}, nil
}

func (f *fakeSessions) Authenticate(ctx context.Context, secret string) (auth.Principal, error) {
	return auth.NewSessionService(f, testClock{now: time.Unix(100, 0).UTC()}).Authenticate(ctx, secret)
}

//nolint:govet // fake dependency layout is kept readable for test fixtures.
type fakeTokens struct {
	mu      sync.Mutex
	records map[[32]byte]auth.TokenRecord
}

func newFakeTokens() *fakeTokens { return &fakeTokens{records: make(map[[32]byte]auth.TokenRecord)} }

func (f *fakeTokens) Put(_ context.Context, record auth.TokenRecord) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.records[record.Digest] = record
	return nil
}

func (f *fakeTokens) Take(_ context.Context, digest [32]byte, now time.Time) (auth.TokenRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	record, ok := f.records[digest]
	if !ok || record.UsedAt != nil || record.RevokedAt != nil || !now.Before(record.ExpiresAt) {
		return auth.TokenRecord{}, auth.ErrTokenUnavailable
	}
	record.UsedAt = &now
	f.records[digest] = record
	return record, nil
}

func (f *fakeTokens) Revoke(_ context.Context, digest [32]byte, now time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	record, ok := f.records[digest]
	if !ok {
		return auth.ErrTokenUnavailable
	}
	record.RevokedAt = &now
	f.records[digest] = record
	return nil
}

type fakeThrottle struct{ allowed bool }

func (f *fakeThrottle) Allow(context.Context, string, time.Time) (bool, error) { return f.allowed, nil }

type fakeAudit struct{ actions []string }

func (f *fakeAudit) Record(_ context.Context, event account.AuditEvent) error {
	f.actions = append(f.actions, event.Action)
	return nil
}
