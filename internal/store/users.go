package store

import (
	"context"
	"time"

	"github.com/google/uuid"

	"gitlab.com/fueltracker/fueltracker/internal/store/gen"
)

// CreateUser persists an account.
func (s *Store) CreateUser(ctx context.Context, user User) (User, error) {
	row, err := s.q.CreateUser(ctx, gen.CreateUserParams{
		ID: user.ID, Email: user.Email, PasswordHash: user.PasswordHash,
		DisplayName: user.DisplayName,
	})
	if err != nil {
		return User{}, mapError("create user", err)
	}
	return User{
		ID: row.ID, Email: row.Email, PasswordHash: row.PasswordHash,
		DisplayName: row.DisplayName, CreatedAt: row.CreatedAt,
		UpdatedAt: row.UpdatedAt, RowVersion: row.RowVersion,
	}, nil
}

// GetUser returns an account by ID.
func (s *Store) GetUser(ctx context.Context, id uuid.UUID) (User, error) {
	row, err := s.q.GetUser(ctx, id)
	if err != nil {
		return User{}, mapError("get user", err)
	}
	return User{
		ID: row.ID, Email: row.Email, PasswordHash: row.PasswordHash,
		DisplayName: row.DisplayName, CreatedAt: row.CreatedAt,
		UpdatedAt: row.UpdatedAt, RowVersion: row.RowVersion,
	}, nil
}

// GetUserByEmail returns an account by normalized email.
func (s *Store) GetUserByEmail(ctx context.Context, email string) (User, error) {
	row, err := s.q.GetUserByEmail(ctx, email)
	if err != nil {
		return User{}, mapError("get user by email", err)
	}
	return User{
		ID: row.ID, Email: row.Email, PasswordHash: row.PasswordHash,
		DisplayName: row.DisplayName, CreatedAt: row.CreatedAt,
		UpdatedAt: row.UpdatedAt, RowVersion: row.RowVersion,
	}, nil
}

// CreateToken persists an owner-scoped personal access token.
func (s *Store) CreateToken(ctx context.Context, token Token) (Token, error) {
	row, err := s.q.CreateToken(ctx, gen.CreateTokenParams{
		ID: token.ID, UserID: token.UserID, TokenHash: token.Hash,
		Name: token.Name, ExpiresAt: nullableTime(token.ExpiresAt),
	})
	if err != nil {
		return Token{}, mapError("create token", err)
	}
	return tokenFromRow(row), nil
}

// GetToken returns a token only for its owner.
func (s *Store) GetToken(ctx context.Context, ownerID, tokenID uuid.UUID) (Token, error) {
	row, err := s.q.GetToken(ctx, gen.GetTokenParams{ID: tokenID, UserID: ownerID})
	if err != nil {
		return Token{}, mapError("get token", err)
	}
	return tokenFromRow(row), nil
}

// RevokeToken revokes an owner-scoped token when version matches.
func (s *Store) RevokeToken(ctx context.Context, ownerID, tokenID uuid.UUID, version int64, revokedAt time.Time) error {
	rows, err := s.q.RevokeToken(ctx, gen.RevokeTokenParams{
		ID: tokenID, UserID: ownerID, RevokedAt: nullableTime(&revokedAt),
		RowVersion: version,
	})
	if err != nil {
		return mapError("revoke token", err)
	}
	if rows == 0 {
		return ErrNotFound
	}
	return nil
}

func tokenFromRow(row gen.PersonalAccessToken) Token {
	return Token{
		ID: row.ID, UserID: row.UserID, Hash: row.TokenHash, Name: row.Name,
		ExpiresAt: timeValue(row.ExpiresAt), RevokedAt: timeValue(row.RevokedAt),
		LastUsedAt: timeValue(row.LastUsedAt), CreatedAt: row.CreatedAt,
		RowVersion: row.RowVersion,
	}
}
