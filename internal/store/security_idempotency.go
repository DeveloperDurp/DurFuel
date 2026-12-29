package store

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"

	"gitlab.com/fueltracker/fueltracker/internal/security"
	"gitlab.com/fueltracker/fueltracker/internal/store/gen"
)

// ClaimIdempotency uses the PostgreSQL unique key as the concurrency gate.
func (s *Store) ClaimIdempotency(
	ctx context.Context, principal, operation, key string, fingerprint [32]byte, expiresAt time.Time,
) (security.IdempotencyEntry, bool, error) {
	userID, err := uuid.Parse(principal)
	if err != nil {
		return security.IdempotencyEntry{}, false, security.ErrIdempotencyKeyInvalid
	}
	row, err := s.q.ClaimIdempotency(ctx, gen.ClaimIdempotencyParams{
		ID: uuid.New(), UserID: userID, Operation: operation, IdempotencyKey: key,
		RequestHash: fingerprint[:], ExpiresAt: expiresAt,
	})
	if err != nil {
		return security.IdempotencyEntry{}, false, mapError("claim idempotency key", err)
	}
	entry := security.IdempotencyEntry{
		ExpiresAt: row.ExpiresAt, Complete: !row.InFlight,
		Response: security.IdempotencyResponse{
			Body: append([]byte(nil), row.ResponseBody...), Headers: decodeHeaders(row.ResponseHeaders),
		},
		Fingerprint: [32]byte{},
	}
	copy(entry.Fingerprint[:], row.RequestHash)
	if row.StatusCode != nil {
		entry.Response.Status = int(*row.StatusCode)
	}
	return entry, row.Claimed, nil
}

// CompleteIdempotency atomically seals the owner response for exact replay.
func (s *Store) CompleteIdempotency(
	ctx context.Context, principal, operation, key string, response security.IdempotencyResponse,
) error {
	userID, err := uuid.Parse(principal)
	if err != nil {
		return security.ErrIdempotencyKeyInvalid
	}
	headers, err := json.Marshal(response.Headers)
	if err != nil {
		return fmt.Errorf("marshal idempotency response headers: %w", err)
	}
	if response.Status < 100 || response.Status > 599 {
		return fmt.Errorf("complete idempotency: invalid response status %d", response.Status)
	}
	status := int32(response.Status)
	rows, err := s.q.CompleteIdempotency(ctx, gen.CompleteIdempotencyParams{
		UserID: userID, Operation: operation, IdempotencyKey: key, StatusCode: &status,
		ResponseBody: response.Body, ResponseHeaders: headers,
	})
	if err != nil {
		return mapError("complete idempotency key", err)
	}
	if rows == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteExpiredIdempotency removes responses past their retention time.
func (s *Store) DeleteExpiredIdempotency(ctx context.Context, now time.Time) error {
	return mapError("delete expired idempotency responses", s.q.DeleteExpiredIdempotency(ctx, now))
}

func decodeHeaders(raw []byte) http.Header {
	if len(raw) == 0 {
		return http.Header{}
	}
	var headers map[string][]string
	if json.Unmarshal(raw, &headers) != nil {
		return http.Header{}
	}
	return http.Header(headers)
}

var _ security.IdempotencyStore = (*Store)(nil)
