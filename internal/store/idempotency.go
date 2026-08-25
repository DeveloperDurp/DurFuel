package store

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/google/uuid"

	"gitlab.com/fueltracker/fueltracker/internal/store/gen"
)

// IdempotencyResponse is a stored replayable HTTP response.
//
//nolint:govet // field order follows the persisted response contract.
type IdempotencyResponse struct {
	CreatedAt   time.Time
	ExpiresAt   time.Time
	Operation   string
	Key         string
	RequestHash []byte
	Body        json.RawMessage
	Headers     http.Header
	StatusCode  int32
	InFlight    bool
	ID          uuid.UUID
	UserID      uuid.UUID
}

// GetIdempotency returns an unexpired response for an owner and key.
func (s *Store) GetIdempotency(
	ctx context.Context, ownerID uuid.UUID, key string, now time.Time,
) (IdempotencyResponse, error) {
	row, err := s.q.GetIdempotency(ctx, gen.GetIdempotencyParams{
		UserID: ownerID, Operation: "", IdempotencyKey: key, ExpiresAt: now,
	})
	if err != nil {
		return IdempotencyResponse{}, mapError("get idempotency response", err)
	}
	return IdempotencyResponse{
		ID: row.ID, UserID: row.UserID, Operation: row.Operation, Key: row.IdempotencyKey,
		RequestHash: row.RequestHash, StatusCode: statusValue(row.StatusCode),
		Body: row.ResponseBody, Headers: headersFromJSON(row.ResponseHeaders), InFlight: row.InFlight,
		CreatedAt: row.CreatedAt, ExpiresAt: row.ExpiresAt,
	}, nil
}

// PutIdempotency stores a replayable owner-scoped response.
func (s *Store) PutIdempotency(ctx context.Context, response IdempotencyResponse) (IdempotencyResponse, error) {
	row, err := s.q.PutIdempotency(ctx, gen.PutIdempotencyParams{
		ID: response.ID, UserID: response.UserID, Operation: response.Operation, IdempotencyKey: response.Key,
		RequestHash: response.RequestHash, StatusCode: &response.StatusCode,
		ResponseBody: response.Body, ResponseHeaders: headersToJSON(response.Headers), ExpiresAt: response.ExpiresAt,
	})
	if err != nil {
		return IdempotencyResponse{}, mapError("put idempotency response", err)
	}
	return IdempotencyResponse{
		ID: row.ID, UserID: row.UserID, Operation: row.Operation, Key: row.IdempotencyKey,
		RequestHash: row.RequestHash, StatusCode: statusValue(row.StatusCode),
		Body: row.ResponseBody, Headers: headersFromJSON(row.ResponseHeaders), InFlight: row.InFlight,
		CreatedAt: row.CreatedAt, ExpiresAt: row.ExpiresAt,
	}, nil
}

func headersToJSON(headers http.Header) []byte {
	if headers == nil {
		return []byte(`{}`)
	}
	encoded, err := json.Marshal(headers)
	if err != nil {
		return []byte(`{}`)
	}
	return encoded
}

func headersFromJSON(raw []byte) http.Header {
	var headers map[string][]string
	if json.Unmarshal(raw, &headers) != nil {
		return http.Header{}
	}
	return http.Header(headers)
}

func statusValue(value *int32) int32 {
	if value == nil {
		return 0
	}
	return *value
}

// DeleteExpiredIdempotency removes responses past their retention time.
func (s *Store) DeleteExpiredIdempotency(ctx context.Context, now time.Time) error {
	return mapError("delete expired idempotency responses", s.q.DeleteExpiredIdempotency(ctx, now))
}
