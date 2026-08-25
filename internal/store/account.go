package store

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"gitlab.com/fueltracker/fueltracker/internal/account"
	"gitlab.com/fueltracker/fueltracker/internal/auth"
	"gitlab.com/fueltracker/fueltracker/internal/security"
	"gitlab.com/fueltracker/fueltracker/internal/store/gen"
)

type (
	accountUserStore    struct{ store *Store }
	accountSessionStore struct{ store *Store }
	accountAuditStore   struct{ store *Store }
	accountThrottle     struct {
		store *Store
		clock auth.Clock
	}
)

// AccountRepositories returns PostgreSQL-backed account lifecycle adapters.
func (s *Store) AccountRepositories(clock auth.Clock) account.Repositories {
	return account.Repositories{
		Users: accountUserStore{store: s}, Sessions: accountSessionStore{store: s},
		Tokens: authTokenStore{store: s}, Throttle: accountThrottle{store: s, clock: clock},
		Audit: accountAuditStore{store: s}, Lifecycle: s, Verification: s,
	}
}

func (a accountUserStore) Create(ctx context.Context, user account.User) error {
	_, err := a.store.q.CreateUser(ctx, gen.CreateUserParams{
		ID: uuid.MustParse(string(user.ID)), Email: user.Email.String(), PasswordHash: user.Password.String(),
	})
	return mapError("create account", err)
}

func (a accountUserStore) CreateWithVerification(ctx context.Context, user account.User, token auth.TokenRecord) error {
	return a.store.InTransaction(ctx, func(txContext context.Context, txStore *Store) error {
		if err := (accountUserStore{store: txStore}).Create(txContext, user); err != nil {
			return err
		}
		userID := uuid.MustParse(string(user.ID))
		_, err := txStore.q.CreateVerificationToken(txContext, gen.CreateVerificationTokenParams{
			ID: uuid.New(), UserID: userID, TokenHash: token.Digest[:],
			Purpose: string(token.Kind), ExpiresAt: token.ExpiresAt,
		})
		return mapError("create verification token", err)
	})
}

func (a accountUserStore) GetByEmail(ctx context.Context, email auth.Email) (account.User, error) {
	row, err := a.store.q.GetUserByEmail(ctx, email.String())
	if err != nil {
		mapped := mapError("get account by email", err)
		if errors.Is(mapped, ErrNotFound) {
			return account.User{}, auth.ErrUserNotFound
		}
		return account.User{}, mapped
	}
	return accountUserFromRow(row)
}

func (a accountUserStore) GetByID(ctx context.Context, id auth.UserID) (account.User, error) {
	row, err := a.store.q.GetUser(ctx, uuid.MustParse(string(id)))
	if err != nil {
		if errors.Is(mapError("get account", err), ErrNotFound) {
			return account.User{}, auth.ErrUserNotFound
		}
		return account.User{}, mapError("get account", err)
	}
	return accountUserFromRow(row)
}

func (a accountUserStore) SetVerified(ctx context.Context, id auth.UserID) error {
	now := time.Now().UTC()
	userID := uuid.MustParse(string(id))
	rows, err := a.store.q.SetUserVerified(ctx, gen.SetUserVerifiedParams{
		ID: userID, VerifiedAt: nullableTime(&now),
	})
	if err != nil {
		return mapError("verify account", err)
	}
	if rows == 0 {
		return account.ErrTokenInvalid
	}
	return nil
}

func (a accountUserStore) UpdatePassword(ctx context.Context, id auth.UserID, hash auth.PasswordHash) error {
	rows, err := a.store.q.UpdateUserPassword(ctx, gen.UpdateUserPasswordParams{
		ID: uuid.MustParse(string(id)), PasswordHash: hash.String(), UpdatedAt: time.Now().UTC(),
	})
	if err != nil {
		return mapError("update account password", err)
	}
	if rows == 0 {
		return auth.ErrUserNotFound
	}
	return nil
}

// ConsumeAndVerify atomically consumes verification, marks the account verified, and audits it.
func (s *Store) ConsumeAndVerify(
	ctx context.Context, attempt account.VerificationAttempt,
) (auth.UserID, error) {
	var userID auth.UserID
	err := s.InTransaction(ctx, func(txContext context.Context, txStore *Store) error {
		token, err := txStore.q.ConsumeVerificationToken(txContext, gen.ConsumeVerificationTokenParams{
			TokenHash: attempt.Digest[:], ConsumedAt: nullableTime(&attempt.At),
		})
		if err != nil || auth.TokenKind(token.Purpose) != auth.TokenEmailVerification {
			return account.ErrTokenInvalid
		}
		userID = auth.UserID(token.UserID.String())
		rows, err := txStore.q.SetUserVerified(txContext, gen.SetUserVerifiedParams{
			ID: token.UserID, VerifiedAt: nullableTime(&attempt.At),
		})
		if err != nil || rows == 0 {
			return account.ErrTokenInvalid
		}
		event := attempt.Audit
		event.UserID = &userID
		if event.OccurredAt.IsZero() {
			event.OccurredAt = attempt.At
		}
		return (accountAuditStore{store: txStore}).Record(txContext, event)
	})
	if err != nil {
		return "", err
	}
	return userID, nil
}

func accountUserFromRow(row gen.User) (account.User, error) {
	email, err := auth.NewEmail(row.Email)
	if err != nil {
		return account.User{}, err
	}
	hash, err := auth.ParsePasswordHash(row.PasswordHash)
	if err != nil {
		return account.User{}, err
	}
	return account.User{
		ID: auth.UserID(row.ID.String()), Email: email, Password: hash,
		Verified: row.VerifiedAt.Valid,
	}, nil
}

func (a accountSessionStore) Put(ctx context.Context, record auth.SessionRecord) error {
	return authSessionStore(a).Put(ctx, record)
}

func (a accountSessionStore) Get(ctx context.Context, digest [32]byte, now time.Time) (auth.SessionRecord, error) {
	return authSessionStore(a).Get(ctx, digest, now)
}

func (a accountSessionStore) Revoke(ctx context.Context, digest [32]byte, now time.Time) error {
	return authSessionStore(a).Revoke(ctx, digest, now)
}

func (a accountSessionStore) Rotate(
	ctx context.Context, oldDigest, newDigest [32]byte, now time.Time,
) (auth.SessionRecord, error) {
	return authSessionStore(a).Rotate(ctx, oldDigest, newDigest, now)
}

func (a accountSessionStore) RevokeAll(ctx context.Context, id auth.UserID, now time.Time) error {
	rows, err := a.store.q.RevokeAllAuthSessions(ctx, gen.RevokeAllAuthSessionsParams{
		UserID: uuid.MustParse(string(id)), RevokedAt: nullableTime(&now),
	})
	if err != nil {
		return mapError("revoke account sessions", err)
	}
	if rows == 0 {
		return nil
	}
	return nil
}

func (a accountSessionStore) List(ctx context.Context, id auth.UserID, _ time.Time) ([]account.Session, error) {
	rows, err := a.store.q.ListAuthSessions(ctx, uuid.MustParse(string(id)))
	if err != nil {
		return nil, mapError("list account sessions", err)
	}
	result := make([]account.Session, 0, len(rows))
	for _, row := range rows {
		result = append(result, account.Session{
			ID: row.ID, ExpiresAt: row.ExpiresAt, CreatedAt: row.CreatedAt,
			RevokedAt: timeValue(row.RevokedAt),
		})
	}
	return result, nil
}

func (a accountSessionStore) RevokeOwned(
	ctx context.Context, userID auth.UserID, sessionID uuid.UUID, now time.Time,
) error {
	rows, err := a.store.db.Exec(ctx,
		"UPDATE sessions SET revoked_at=$3, row_version=row_version+1 "+
			"WHERE id=$1 AND user_id=$2 AND revoked_at IS NULL",
		sessionID, uuid.MustParse(string(userID)), now,
	)
	if err != nil {
		return mapError("revoke owned session", err)
	}
	if rows.RowsAffected() == 0 {
		return auth.ErrSessionUnavailable
	}
	return nil
}

func (a accountAuditStore) Record(ctx context.Context, event account.AuditEvent) error {
	var userID *uuid.UUID
	if event.UserID != nil {
		parsed := uuid.MustParse(string(*event.UserID))
		userID = &parsed
	}
	var entityID *uuid.UUID
	if event.EntityID != nil {
		entityID = event.EntityID
	}
	_, err := a.store.q.CreateAudit(ctx, gen.CreateAuditParams{
		ID: event.ID, UserID: nullableUUID(userID), Action: event.Action,
		EntityType: "account", EntityID: nullableUUID(entityID), OccurredAt: event.OccurredAt,
		Metadata: []byte(`{}`),
	})
	return mapError("record account audit", err)
}

func (a accountThrottle) Allow(ctx context.Context, subject string, now time.Time) (bool, error) {
	window, err := a.store.ConsumeRate(ctx, subject, now, security.RateLimit{Limit: 5, Window: time.Hour})
	if err != nil {
		return false, err
	}
	return window.Count <= 5, nil
}

// ReplacePasswordAndRevokeSessions atomically changes credentials and sessions.
func (s *Store) ReplacePasswordAndRevokeSessions(
	ctx context.Context, replacement account.PasswordReplacement,
) error {
	return s.InTransaction(ctx, func(txContext context.Context, txStore *Store) error {
		passwordRows, err := txStore.q.UpdateUserPassword(txContext, gen.UpdateUserPasswordParams{
			ID:           uuid.MustParse(string(replacement.UserID)),
			PasswordHash: replacement.Hash.String(),
			UpdatedAt:    replacement.At,
		})
		if err != nil || passwordRows == 0 {
			return mapError("update account password", err)
		}
		if _, err = txStore.q.RevokeAllAuthSessions(txContext, gen.RevokeAllAuthSessionsParams{
			UserID: uuid.MustParse(string(replacement.UserID)), RevokedAt: nullableTime(&replacement.At),
		}); err != nil {
			return mapError("revoke account sessions", err)
		}
		event := replacement.Audit
		event.UserID = &replacement.UserID
		if event.OccurredAt.IsZero() {
			event.OccurredAt = replacement.At
		}
		return (accountAuditStore{store: txStore}).Record(txContext, event)
	})
}

var (
	_ account.UserRepository              = accountUserStore{}
	_ account.TransactionalUserRepository = accountUserStore{}
	_ account.SessionRepository           = accountSessionStore{}
	_ account.Auditor                     = accountAuditStore{}
	_ account.Throttler                   = accountThrottle{}
	_ account.PasswordLifecycle           = (*Store)(nil)
	_ account.VerificationLifecycle       = (*Store)(nil)
)
