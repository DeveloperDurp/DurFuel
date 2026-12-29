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
	ctx context.Context, request security.IdempotencyRequest, fingerprint [32]byte, now, expiresAt time.Time,
) (security.IdempotencyEntry, bool, error) {
	userID, err := uuid.Parse(request.Principal)
	if err != nil {
		return security.IdempotencyEntry{}, false, security.ErrIdempotencyKeyInvalid
	}
	id := uuid.New()
	row, err := s.q.ClaimIdempotency(ctx, gen.ClaimIdempotencyParams{
		ID: id, UserID: userID, Operation: request.Operation, IdempotencyKey: request.Key,
		RequestHash: fingerprint[:], CreatedAt: now, ExpiresAt: expiresAt,
	})
	if err != nil {
		return security.IdempotencyEntry{}, false, mapError("claim idempotency key", err)
	}
	entry := security.IdempotencyEntry{
		ID: row.ID, ExpiresAt: row.ExpiresAt, Complete: !row.InFlight,
		Response: security.IdempotencyResponse{
			Body: append([]byte(nil), row.ResponseBody...), Headers: decodeHeaders(row.ResponseHeaders),
		},
	}
	copy(entry.Fingerprint[:], row.RequestHash)
	if row.StatusCode != nil {
		entry.Response.Status = int(*row.StatusCode)
	}
	return entry, row.ID == id, nil
}

// CompleteIdempotency atomically seals the owner response for exact replay.
func (s *Store) CompleteIdempotency(
	ctx context.Context, request security.IdempotencyRequest, id uuid.UUID,
	response security.IdempotencyResponse, now time.Time,
) error {
	userID, err := uuid.Parse(request.Principal)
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
		UserID: userID, Operation: request.Operation, IdempotencyKey: request.Key, StatusCode: &status,
		ID: id, ResponseBody: response.Body, ResponseHeaders: headers, ExpiresAt: now,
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
