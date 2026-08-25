package store

import (
	"context"
	"encoding/hex"
	"fmt"
	"time"

	"github.com/google/uuid"

	"gitlab.com/fueltracker/fueltracker/internal/security"
)

const createPATSQL = `INSERT INTO personal_access_tokens
(id,user_id,token_hash,name,expires_at) VALUES ($1,$2,$3,$4,$5)`

const createPATScopeSQL = `INSERT INTO personal_access_token_scopes
(token_id,scope) VALUES ($1,$2)`

const findPATSQL = `SELECT id,user_id,name,expires_at,revoked_at,last_used_at
FROM personal_access_tokens WHERE token_hash=$1`

const (
	touchPATSQL  = `UPDATE personal_access_tokens SET last_used_at=$2 WHERE id=$1`
	revokePATSQL = `UPDATE personal_access_tokens SET revoked_at=$2,row_version=row_version+1
WHERE id=$1 AND revoked_at IS NULL`
)

// ListPATs returns owner-scoped public PAT metadata without token hashes.
func (s *Store) ListPATs(ctx context.Context, userID string) ([]security.PATRecord, error) {
	owner, err := uuid.Parse(userID)
	if err != nil {
		return nil, security.ErrInvalidPAT
	}
	rows, err := s.db.Query(ctx, `SELECT t.id,t.name,t.expires_at,t.revoked_at,t.last_used_at,
COALESCE(array_agg(s.scope ORDER BY s.scope) FILTER (WHERE s.scope IS NOT NULL), '{}')
FROM personal_access_tokens t LEFT JOIN personal_access_token_scopes s ON s.token_id=t.id
WHERE t.user_id=$1 GROUP BY t.id ORDER BY t.created_at DESC,t.id DESC`, owner)
	if err != nil {
		return nil, mapError("list personal access tokens", err)
	}
	defer rows.Close()
	result := make([]security.PATRecord, 0)
	for rows.Next() {
		var record security.PATRecord
		var id uuid.UUID
		var expiresAt, revokedAt, lastUsedAt *time.Time
		var scopes []string
		if err = rows.Scan(&id, &record.Name, &expiresAt, &revokedAt, &lastUsedAt, &scopes); err != nil {
			return nil, mapError("scan personal access token", err)
		}
		record.ID, record.Principal = id.String(), userID
		record.ExpiresAt = valueTime(expiresAt)
		record.RevokedAt = valueTime(revokedAt)
		record.LastUsedAt = valueTime(lastUsedAt)
		for _, scope := range scopes {
			record.Scopes = append(record.Scopes, security.Scope(scope))
		}
		result = append(result, record)
	}
	if err = rows.Err(); err != nil {
		return nil, mapError("list personal access tokens", err)
	}
	return result, nil
}

// RevokePATForOwner enforces ownership at the mutation boundary.
func (s *Store) RevokePATForOwner(ctx context.Context, userID, tokenID string, now time.Time) error {
	owner, err := uuid.Parse(userID)
	if err != nil {
		return security.ErrInvalidPAT
	}
	token, err := uuid.Parse(tokenID)
	if err != nil {
		return security.ErrInvalidPAT
	}
	result, err := s.db.Exec(ctx, `UPDATE personal_access_tokens SET revoked_at=$3,row_version=row_version+1
WHERE id=$1 AND user_id=$2 AND revoked_at IS NULL`, token, owner, now)
	if err != nil {
		return mapError("revoke owned personal access token", err)
	}
	if result.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// CreatePAT persists a hash-only PAT and all scopes in one transaction.
func (s *Store) CreatePAT(ctx context.Context, record security.PATRecord) error {
	id, userID, hash, err := patValues(record)
	if err != nil {
		return err
	}
	return s.InTransaction(ctx, func(txctx context.Context, tx *Store) error {
		_, err = tx.db.Exec(txctx, createPATSQL, id, userID, hash, record.Name, nullableTimeValue(record.ExpiresAt))
		if err != nil {
			return mapError("create personal access token", err)
		}
		for _, scope := range record.Scopes {
			if _, err = tx.db.Exec(txctx, createPATScopeSQL, id, string(scope)); err != nil {
				return mapError("create personal access token scope", err)
			}
		}
		return nil
	})
}

// FindPATByHash looks up only the persisted hash, never the raw token.
func (s *Store) FindPATByHash(ctx context.Context, tokenHash string) (security.PATRecord, error) {
	hash, err := hex.DecodeString(tokenHash)
	if err != nil || len(hash) != 32 {
		return security.PATRecord{}, security.ErrInvalidPAT
	}
	var record security.PATRecord
	var id, userID uuid.UUID
	var expiresAt, revokedAt, lastUsedAt *time.Time
	row := s.db.QueryRow(ctx, findPATSQL, hash)
	if err = row.Scan(&id, &userID, &record.Name, &expiresAt, &revokedAt, &lastUsedAt); err != nil {
		return security.PATRecord{}, mapError("find personal access token", err)
	}
	rows, err := s.db.Query(ctx, `SELECT scope FROM personal_access_token_scopes WHERE token_id=$1 ORDER BY scope`, id)
	if err != nil {
		return security.PATRecord{}, mapError("list personal access token scopes", err)
	}
	defer rows.Close()
	for rows.Next() {
		var scope string
		if err = rows.Scan(&scope); err != nil {
			return security.PATRecord{}, mapError("scan personal access token scope", err)
		}
		record.Scopes = append(record.Scopes, security.Scope(scope))
	}
	if err = rows.Err(); err != nil {
		return security.PATRecord{}, mapError("list personal access token scopes", err)
	}
	record.ID, record.Principal = id.String(), userID.String()
	record.TokenHash, record.ExpiresAt = tokenHash, valueTime(expiresAt)
	record.RevokedAt, record.LastUsedAt = valueTime(revokedAt), valueTime(lastUsedAt)
	return record, nil
}

// TouchPAT updates last-used only when the security service throttle expires.
func (s *Store) TouchPAT(ctx context.Context, id string, now time.Time) error {
	tokenID, err := uuid.Parse(id)
	if err != nil {
		return security.ErrInvalidPAT
	}
	_, err = s.db.Exec(ctx, touchPATSQL, tokenID, now)
	return mapError("touch personal access token", err)
}

// RevokePAT marks a PAT revoked and increments its row version.
func (s *Store) RevokePAT(ctx context.Context, id string, now time.Time) error {
	tokenID, err := uuid.Parse(id)
	if err != nil {
		return security.ErrInvalidPAT
	}
	result, err := s.db.Exec(ctx, revokePATSQL, tokenID, now)
	if err != nil {
		return mapError("revoke personal access token", err)
	}
	if result.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func patValues(record security.PATRecord) (uuid.UUID, uuid.UUID, []byte, error) {
	id, err := uuid.Parse(record.ID)
	if err != nil {
		return uuid.Nil, uuid.Nil, nil, fmt.Errorf("parse PAT ID: %w", err)
	}
	userID, err := uuid.Parse(record.Principal)
	if err != nil {
		return uuid.Nil, uuid.Nil, nil, fmt.Errorf("parse PAT principal: %w", err)
	}
	hash, err := hex.DecodeString(record.TokenHash)
	if err != nil || len(hash) != 32 {
		return uuid.Nil, uuid.Nil, nil, security.ErrInvalidPAT
	}
	return id, userID, hash, nil
}

func nullableTimeValue(value time.Time) *time.Time {
	if value.IsZero() {
		return nil
	}
	return &value
}

func valueTime(value *time.Time) time.Time {
	if value == nil {
		return time.Time{}
	}
	return *value
}

var _ security.PATStore = (*Store)(nil)
