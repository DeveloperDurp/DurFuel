package store

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"gitlab.com/fueltracker/fueltracker/internal/account"
	"gitlab.com/fueltracker/fueltracker/internal/auth"
	"gitlab.com/fueltracker/fueltracker/internal/security"
	"gitlab.com/fueltracker/fueltracker/internal/store/gen"
)

type (
	accountUserStore  struct{ store *Store }
	accountAuditStore struct{ store *Store }
	accountThrottle   struct{ store *Store }
)

// AccountRepositories returns PostgreSQL-backed account lifecycle adapters.
func (s *Store) AccountRepositories() account.Repositories {
	return account.Repositories{
		Users: accountUserStore{store: s}, Sessions: authSessionStore{store: s},
		Tokens: authTokenStore{store: s}, Throttle: accountThrottle{store: s},
		Audit: accountAuditStore{store: s}, Lifecycle: s, Verification: s,
	}
}

func (a accountUserStore) CreateWithVerification(ctx context.Context, user account.User, token auth.TokenRecord) error {
	return a.store.InTransaction(ctx, func(txContext context.Context, txStore *Store) error {
		userID := uuid.MustParse(string(user.ID))
		err := txStore.q.CreateUser(txContext, gen.CreateUserParams{
			ID: userID, Email: user.Email.String(), PasswordHash: user.Password.String(),
		})
		if err != nil {
			return mapError("create account", err)
		}
		_, err = txStore.q.CreateVerificationToken(txContext, gen.CreateVerificationTokenParams{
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

// A purpose mismatch returns an error to the enclosing transaction so the
// token remains available for its intended use.
func (s *Store) consumeAccountToken(
	ctx context.Context, attempt account.VerificationAttempt, kind auth.TokenKind,
) (uuid.UUID, error) {
	token, err := s.q.ConsumeVerificationToken(ctx, gen.ConsumeVerificationTokenParams{
		TokenHash: attempt.Digest[:], ConsumedAt: nullableTime(&attempt.At),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, account.ErrTokenInvalid
	}
	if err != nil {
		return uuid.Nil, mapError("consume account token", err)
	}
	if auth.TokenKind(token.Purpose) != kind {
		return uuid.Nil, account.ErrTokenInvalid
	}
	return token.UserID, nil
}

// ConsumeAndVerify atomically consumes verification, marks the account verified, and audits it.
func (s *Store) ConsumeAndVerify(
	ctx context.Context, attempt account.VerificationAttempt,
) (auth.UserID, error) {
	var userID auth.UserID
	err := s.InTransaction(ctx, func(txContext context.Context, txStore *Store) error {
		id, err := txStore.consumeAccountToken(txContext, attempt, auth.TokenEmailVerification)
		if err != nil {
			return err
		}
		userID = auth.UserID(id.String())
		rows, err := txStore.q.SetUserVerified(txContext, gen.SetUserVerifiedParams{
			ID: id, VerifiedAt: nullableTime(&attempt.At),
		})
		if err != nil {
			return mapError("verify account", err)
		}
		if rows == 0 {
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

// WithLogin keeps the verified credentials current through session issuance.
// A reset must either replace the hash before this check or revoke the new session.
func (a authSessionStore) WithLogin(ctx context.Context, user account.User, issue func(auth.SessionStore) error) error {
	return a.store.runInTx(ctx, func(txCtx context.Context, tx *Store) error {
		var hash string
		err := tx.db.QueryRow(txCtx,
			"SELECT password_hash FROM users WHERE id=$1 AND verified_at IS NOT NULL FOR SHARE",
			uuid.MustParse(string(user.ID))).Scan(&hash)
		if errors.Is(err, pgx.ErrNoRows) {
			return account.ErrInvalidCredentials
		}
		if err != nil {
			return mapError("lock login account", err)
		}
		if hash != user.Password.String() {
			return account.ErrInvalidCredentials
		}
		return issue(authSessionStore{store: tx})
	})
}

func (a authSessionStore) RevokeAll(ctx context.Context, id auth.UserID, now time.Time) error {
	_, err := a.store.q.RevokeAllAuthSessions(ctx, gen.RevokeAllAuthSessionsParams{
		UserID: uuid.MustParse(string(id)), RevokedAt: nullableTime(&now),
	})
	return mapError("revoke account sessions", err)
}

func (a authSessionStore) List(ctx context.Context, id auth.UserID, _ time.Time) ([]account.Session, error) {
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

func (a authSessionStore) RevokeOwned(
	ctx context.Context, userID auth.UserID, sessionID uuid.UUID, now time.Time,
) error {
	rows, err := a.store.db.Exec(ctx,
		"UPDATE sessions SET revoked_at=GREATEST($3,created_at), row_version=row_version+1 "+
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
	_, err := a.store.q.CreateAudit(ctx, gen.CreateAuditParams{
		ID: event.ID, UserID: nullableUUID(userID), Action: event.Action,
		EntityType: "account", EntityID: nullableUUID(nil), OccurredAt: event.OccurredAt,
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

// CheckPasswordReset checks eligibility without reserving or consuming the token.
func (s *Store) CheckPasswordReset(ctx context.Context, digest [32]byte, at time.Time) error {
	live, err := s.q.HasLivePasswordReset(ctx, gen.HasLivePasswordResetParams{TokenHash: digest[:], ExpiresAt: at})
	if err != nil {
		return mapError("check password reset token", err)
	}
	if !live {
		return account.ErrTokenInvalid
	}
	return nil
}

// ConsumeAndReset binds the replacement to the owner of a live reset token.
func (s *Store) ConsumeAndReset(
	ctx context.Context, attempt account.VerificationAttempt, hash auth.PasswordHash,
) (auth.UserID, error) {
	var userID auth.UserID
	err := s.InTransaction(ctx, func(txContext context.Context, txStore *Store) error {
		id, err := txStore.consumeAccountToken(txContext, attempt, auth.TokenPasswordReset)
		if err != nil {
			return err
		}
		userID = auth.UserID(id.String())
		return txStore.replacePassword(txContext, account.PasswordReplacement{
			UserID: userID, Hash: hash, At: attempt.At, Audit: attempt.Audit,
		})
	})
	if err != nil {
		return "", err
	}
	return userID, nil
}

// ReplacePasswordAndRevokeSessions atomically changes credentials and sessions.
func (s *Store) ReplacePasswordAndRevokeSessions(
	ctx context.Context, replacement account.PasswordReplacement,
) error {
	return s.InTransaction(ctx, func(txContext context.Context, txStore *Store) error {
		return txStore.replacePassword(txContext, replacement)
	})
}

func (txStore *Store) replacePassword(txContext context.Context, replacement account.PasswordReplacement) error {
	passwordRows, err := txStore.q.UpdateUserPassword(txContext, gen.UpdateUserPasswordParams{
		ID:           uuid.MustParse(string(replacement.UserID)),
		PasswordHash: replacement.Hash.String(),
		UpdatedAt:    replacement.At,
	})
	if err != nil {
		return mapError("update account password", err)
	}
	if passwordRows == 0 {
		return auth.ErrUserNotFound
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
}

var (
	_ account.UserRepository        = accountUserStore{}
	_ account.SessionRepository     = authSessionStore{}
	_ account.Auditor               = accountAuditStore{}
	_ account.Throttler             = accountThrottle{}
	_ account.PasswordLifecycle     = (*Store)(nil)
	_ account.VerificationLifecycle = (*Store)(nil)
)
