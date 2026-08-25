package security

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// Idempotency errors map to the API's 4xx problem responses.
var (
	ErrIdempotencyKeyInvalid = errors.New("invalid idempotency key")
)

// IdempotencyRequest identifies one principal-scoped operation attempt.
type IdempotencyRequest struct {
	Principal string
	Operation string
	Key       string
	Body      []byte
}

// IdempotencyResponse is the exact response retained for replay.
//
//nolint:govet // fields mirror the HTTP response contract.
type IdempotencyResponse struct {
	Body    []byte
	Headers http.Header
	Status  int
}

// IdempotencyEntry is the T7 row returned by an atomic claim.
type IdempotencyEntry struct {
	ExpiresAt   time.Time
	Response    IdempotencyResponse
	Fingerprint [32]byte
	Complete    bool
}

// IdempotencyStore requires an atomic unique-key claim backed by PostgreSQL.
type IdempotencyStore interface {
	ClaimIdempotency(context.Context, string, string, string, [32]byte, time.Time) (IdempotencyEntry, bool, error)
	CompleteIdempotency(context.Context, string, string, string, IdempotencyResponse) error
	DeleteExpiredIdempotency(context.Context, time.Time) error
}

// IdempotencyService implements canonical fingerprinting and replay policy.
type IdempotencyService struct {
	store IdempotencyStore
	clock Clock
}

// IdempotencyClaim tells the caller to execute or replay an operation.
//
//nolint:govet // owner and replay fields are the public decision contract.
type IdempotencyClaim struct {
	Owner  bool
	Replay IdempotencyResponse
}

// IdempotencyResult is a convenient concurrent-test result carrier.
//
//nolint:govet // test carrier fields remain grouped by result semantics.
type IdempotencyResult struct {
	Result IdempotencyClaim
	Err    error
}

// NewIdempotencyService constructs an idempotency service.
func NewIdempotencyService(store IdempotencyStore, clock Clock) IdempotencyService {
	return IdempotencyService{store: store, clock: clock}
}

// Claim atomically owns a key, reports in-flight reuse, or returns a replay.
func (s IdempotencyService) Claim(ctx context.Context, request IdempotencyRequest) (IdempotencyClaim, error) {
	if err := validateIdempotencyRequest(request); err != nil {
		return IdempotencyClaim{}, err
	}
	fingerprint, err := canonicalFingerprint(request.Body)
	if err != nil {
		return IdempotencyClaim{}, err
	}
	expiresAt := s.clock.Now().Add(24 * time.Hour)
	entry, inserted, err := s.store.ClaimIdempotency(
		ctx, request.Principal, request.Operation, request.Key, fingerprint, expiresAt,
	)
	if err != nil {
		return IdempotencyClaim{}, fmt.Errorf("claim idempotency key: %w", err)
	}
	if inserted {
		return IdempotencyClaim{Owner: true}, nil
	}
	if entry.Fingerprint != fingerprint {
		return IdempotencyClaim{}, ErrIdempotencyPayloadMismatch
	}
	if !entry.Complete {
		return IdempotencyClaim{}, ErrIdempotencyInFlight
	}
	return IdempotencyClaim{Replay: cloneResponse(entry.Response)}, nil
}

// Complete stores the original response for exact future replay.
func (s IdempotencyService) Complete(
	ctx context.Context, request IdempotencyRequest, response IdempotencyResponse,
) error {
	if err := validateIdempotencyRequest(request); err != nil {
		return err
	}
	if response.Status < 100 || response.Status > 599 {
		return errors.New("invalid idempotency response status")
	}
	return s.store.CompleteIdempotency(ctx, request.Principal, request.Operation, request.Key, cloneResponse(response))
}

// Cleanup deletes rows whose 24-hour retention window has elapsed.
func (s IdempotencyService) Cleanup(ctx context.Context) error {
	return s.store.DeleteExpiredIdempotency(ctx, s.clock.Now())
}

func validateIdempotencyRequest(request IdempotencyRequest) error {
	if strings.TrimSpace(request.Principal) == "" || len(request.Principal) > 255 ||
		strings.TrimSpace(request.Operation) == "" || len(request.Operation) > 128 ||
		len(request.Key) == 0 || len(request.Key) > 255 || strings.TrimSpace(request.Key) != request.Key {
		return ErrIdempotencyKeyInvalid
	}
	return nil
}

func canonicalFingerprint(body []byte) ([32]byte, error) {
	var value any
	if err := json.Unmarshal(body, &value); err != nil {
		return [32]byte{}, fmt.Errorf("canonical request body: %w", err)
	}
	canonical, err := json.Marshal(value)
	if err != nil {
		return [32]byte{}, fmt.Errorf("canonical request body: %w", err)
	}
	return sha256.Sum256(canonical), nil
}

func cloneResponse(response IdempotencyResponse) IdempotencyResponse {
	return IdempotencyResponse{
		Status: response.Status, Body: append([]byte(nil), response.Body...), Headers: response.Headers.Clone(),
	}
}
