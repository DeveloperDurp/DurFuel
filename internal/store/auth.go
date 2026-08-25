package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"gitlab.com/fueltracker/fueltracker/internal/auth"
	"gitlab.com/fueltracker/fueltracker/internal/store/gen"
)

type (
	authUserStore    struct{ store *Store }
	authTokenStore   struct{ store *Store }
	authSessionStore struct{ store *Store }
)

// AuthRepositories returns PostgreSQL-backed auth interface adapters.
func (s *Store) AuthRepositories() auth.Repositories {
	return auth.Repositories{
		Users: authUserStore{store: s}, Tokens: authTokenStore{store: s}, Sessions: authSessionStore{store: s},
	}
}

var (
	_ auth.UserStore    = authUserStore{}
	_ auth.SessionStore = authSessionStore{}
	_ auth.TokenStore   = authTokenStore{}
)

func (a authUserStore) GetByEmail(ctx context.Context, email auth.Email) (auth.UserRecord, error) {
	row, err := a.store.q.GetUserByEmail(ctx, email.String())
	if err != nil {
		mapped := mapError("get auth user", err)
		if errors.Is(mapped, ErrNotFound) {
			return auth.UserRecord{}, auth.ErrUserNotFound
		}
		return auth.UserRecord{}, mapped
	}
	parsedEmail, err := auth.NewEmail(row.Email)
	if err != nil {
		return auth.UserRecord{}, fmt.Errorf("map auth user email: %w", err)
	}
	passwordHash, err := auth.ParsePasswordHash(row.PasswordHash)
	if err != nil {
		return auth.UserRecord{}, fmt.Errorf("map auth password hash: %w", err)
	}
	return auth.UserRecord{ID: auth.UserID(row.ID.String()), Email: parsedEmail, PasswordHash: passwordHash}, nil
}

func (a authTokenStore) Put(ctx context.Context, record auth.TokenRecord) error {
	userID, err := uuid.Parse(record.Subject)
	if err != nil {
		return fmt.Errorf("parse token subject: %w", err)
	}
	_, err = a.store.q.CreateVerificationToken(ctx, gen.CreateVerificationTokenParams{
		ID: uuid.New(), UserID: userID, TokenHash: record.Digest[:],
		Purpose: string(record.Kind), ExpiresAt: record.ExpiresAt,
	})
	if err != nil {
		return mapError("create auth token", err)
	}
	return nil
}

func (a authTokenStore) Take(ctx context.Context, digest [32]byte, now time.Time) (auth.TokenRecord, error) {
	row, err := a.store.q.ConsumeVerificationToken(ctx, gen.ConsumeVerificationTokenParams{
		TokenHash: digest[:], ConsumedAt: nullableTime(&now),
	})
	if err != nil {
		return auth.TokenRecord{}, fmt.Errorf("consume auth token: %w", auth.ErrTokenUnavailable)
	}
	return auth.TokenRecord{
		Digest: digest, Kind: auth.TokenKind(row.Purpose), Subject: row.UserID.String(),
		ExpiresAt: row.ExpiresAt, UsedAt: &now,
	}, nil
}

func (a authTokenStore) Revoke(ctx context.Context, digest [32]byte, now time.Time) error {
	rows, err := a.store.q.RevokeVerificationToken(ctx, gen.RevokeVerificationTokenParams{
		TokenHash: digest[:], ConsumedAt: nullableTime(&now),
	})
	if err != nil {
		return mapError("revoke auth token", err)
	}
	if rows == 0 {
		return auth.ErrTokenUnavailable
	}
	return nil
}

func (a authSessionStore) Put(ctx context.Context, record auth.SessionRecord) error {
	userID, err := uuid.Parse(string(record.Principal.UserID))
	if err != nil {
		return fmt.Errorf("parse session principal: %w", err)
	}
	_, err = a.store.q.CreateSession(ctx, gen.CreateSessionParams{
		ID: uuid.New(), UserID: userID, SessionTokenHash: record.Digest[:], ExpiresAt: record.ExpiresAt,
	})
	if err != nil {
		return mapError("create auth session", err)
	}
	return nil
}

func (a authSessionStore) Get(ctx context.Context, digest [32]byte, now time.Time) (auth.SessionRecord, error) {
	row, err := a.store.q.GetAuthSession(ctx, gen.GetAuthSessionParams{SessionTokenHash: digest[:], ExpiresAt: now})
	if err != nil {
		return auth.SessionRecord{}, auth.ErrSessionUnavailable
	}
	return auth.SessionRecord{
		Digest: digest, Principal: auth.Principal{UserID: auth.UserID(row.UserID.String())},
		ExpiresAt: row.ExpiresAt,
	}, nil
}

func (a authSessionStore) Revoke(ctx context.Context, digest [32]byte, now time.Time) error {
	rows, err := a.store.q.RevokeAuthSession(ctx, gen.RevokeAuthSessionParams{
		SessionTokenHash: digest[:], RevokedAt: nullableTime(&now),
	})
	if err != nil {
		return mapError("revoke auth session", err)
	}
	if rows == 0 {
		return auth.ErrSessionUnavailable
	}
	return nil
}

func (a authSessionStore) Rotate(
	ctx context.Context, oldDigest, newDigest [32]byte, now time.Time,
) (auth.SessionRecord, error) {
	row, err := a.store.q.RotateAuthSession(ctx, gen.RotateAuthSessionParams{
		SessionTokenHash: oldDigest[:], SessionTokenHash_2: newDigest[:],
		RevokedAt: nullableTime(&now), ID: uuid.New(),
	})
	if err != nil {
		return auth.SessionRecord{}, auth.ErrSessionUnavailable
	}
	return auth.SessionRecord{
		Digest: newDigest, Principal: auth.Principal{UserID: auth.UserID(row.UserID.String())},
		ExpiresAt: row.ExpiresAt,
	}, nil
}
