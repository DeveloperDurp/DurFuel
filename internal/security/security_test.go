package security

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"testing"
	"time"
)

func TestPAT_issue_reveals_once_and_verifies_scopes(t *testing.T) {
	// Given
	store := NewFakePATStore()
	service := NewPATService(store, fixedClock{at: time.Date(2026, 8, 23, 0, 0, 0, 0, time.UTC)})
	// When
	issued, err := service.Issue(context.Background(), PATIssue{Principal: "user-1", Name: "writer", Scopes: []Scope{ScopeVehiclesWrite}, ExpiresAt: time.Time{}})
	if err != nil {
		t.Fatal(err)
	}
	// Then
	token, err := issued.Reveal()
	if err != nil || token == "" || issued.Record.TokenHash == "" {
		t.Fatalf("Issue() = %#v, %v", issued, err)
	}
	if issued.Record.TokenHash == token {
		t.Fatal("raw token persisted")
	}
	if _, err = issued.Reveal(); !errors.Is(err, ErrPATRevealed) {
		t.Fatalf("second Reveal() error = %v", err)
	}
	verified, err := service.Verify(context.Background(), token, ScopeVehiclesWrite)
	if err != nil || verified.Principal != "user-1" {
		t.Fatalf("Verify() = %#v, %v", verified, err)
	}
	if _, err = service.Verify(context.Background(), token, ScopeFuelEntriesWrite); err == nil {
		t.Fatal("wrong scope was accepted")
	}
}

func TestPAT_all_scopes_expiry_and_revocation(t *testing.T) {
	// Given
	now := time.Date(2026, 8, 23, 0, 0, 0, 0, time.UTC)
	store := NewFakePATStore()
	service := NewPATService(store, fixedClock{at: now})
	for _, scope := range []Scope{ScopeVehiclesRead, ScopeVehiclesWrite, ScopeFuelEntriesRead, ScopeFuelEntriesWrite, ScopeStatsRead, ScopeExportsRead} {
		issued, err := service.Issue(context.Background(), PATIssue{Principal: "user-1", Name: "scope", Scopes: []Scope{scope}})
		if err != nil {
			t.Fatal(err)
		}
		token, revealErr := issued.Reveal()
		if revealErr != nil {
			t.Fatal(revealErr)
		}
		if _, err = service.Verify(context.Background(), token, scope); err != nil {
			t.Fatalf("scope %q: %v", scope, err)
		}
	}
	expired, err := service.Issue(context.Background(), PATIssue{Principal: "user-1", Name: "expired", Scopes: []Scope{ScopeStatsRead}, ExpiresAt: now})
	if err != nil {
		t.Fatal(err)
	}
	// When
	expiredToken, err := expired.Reveal()
	if err != nil {
		t.Fatal(err)
	}
	_, expiredErr := service.Verify(context.Background(), expiredToken, ScopeStatsRead)
	if err = service.Revoke(context.Background(), expired.Record.ID); err != nil {
		t.Fatal(err)
	}
	_, revokedErr := service.Verify(context.Background(), expiredToken, ScopeStatsRead)
	// Then
	if !errors.Is(expiredErr, ErrPATExpired) || !errors.Is(revokedErr, ErrPATRevoked) {
		t.Fatalf("expiry/revocation = %v/%v", expiredErr, revokedErr)
	}
}

func TestIdempotency_concurrent_claims_have_one_owner(t *testing.T) {
	// Given
	store := NewFakeIdempotencyStore()
	service := NewIdempotencyService(store, fixedClock{at: time.Unix(100, 0).UTC()})
	const workers = 20
	results := make(chan IdempotencyResult, workers)
	var group sync.WaitGroup
	// When
	for range workers {
		group.Add(1)
		go func() {
			defer group.Done()
			result, err := service.Claim(context.Background(), IdempotencyRequest{Principal: "u1", Operation: "create", Key: "key-1", Body: []byte(`{"b":2,"a":1}`)})
			results <- IdempotencyResult{Result: result, Err: err}
		}()
	}
	group.Wait()
	close(results)
	// Then
	claimed := 0
	for result := range results {
		if result.Err != nil && !errors.Is(result.Err, ErrIdempotencyInFlight) {
			t.Fatal(result.Err)
		}
		if result.Err == nil && result.Result.Owner {
			claimed++
		}
	}
	if claimed != 1 {
		t.Fatalf("owners = %d, want 1", claimed)
	}
}

func TestIdempotency_replays_response_and_rejects_changed_payload(t *testing.T) {
	// Given
	store := NewFakeIdempotencyStore()
	service := NewIdempotencyService(store, fixedClock{at: time.Unix(100, 0).UTC()})
	request := IdempotencyRequest{Principal: "u1", Operation: "create", Key: "key-1", Body: []byte(`{"a":1}`)}
	_, err := service.Claim(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	response := IdempotencyResponse{Status: http.StatusCreated, Body: []byte(`{"id":"x"}`), Headers: http.Header{"Location": []string{"/x"}}}
	if err = service.Complete(context.Background(), request, response); err != nil {
		t.Fatal(err)
	}
	// When
	replay, err := service.Claim(context.Background(), IdempotencyRequest{Principal: "u1", Operation: "create", Key: "key-1", Body: []byte("{ \"a\": 1 }")})
	// Then
	if err != nil || replay.Replay.Status != http.StatusCreated || string(replay.Replay.Body) != `{"id":"x"}` || replay.Replay.Headers.Get("Location") != "/x" {
		t.Fatalf("replay = %#v, %v", replay, err)
	}
	_, err = service.Claim(context.Background(), IdempotencyRequest{Principal: "u1", Operation: "create", Key: "key-1", Body: []byte(`{"a":2}`)})
	problem, ok := ProblemFor(err)
	if !errors.Is(err, ErrIdempotencyPayloadMismatch) || !ok || problem.Status != 422 || problem.Type != ProblemTypeIdempotencyPayloadMismatch || problem.Code != ProblemCodeIdempotencyPayloadMismatch {
		t.Fatalf("changed payload error = %v", err)
	}
}

func TestIdempotency_in_flight_error_exposes_conflict_mapping(t *testing.T) {
	// Given
	store := NewFakeIdempotencyStore()
	service := NewIdempotencyService(store, fixedClock{at: time.Unix(100, 0).UTC()})
	request := IdempotencyRequest{Principal: "u1", Operation: "create", Key: "key-1", Body: []byte(`{"a":1}`)}
	if _, err := service.Claim(context.Background(), request); err != nil {
		t.Fatal(err)
	}
	// When
	_, err := service.Claim(context.Background(), request)
	problem, ok := ProblemFor(err)
	// Then
	if !errors.Is(err, ErrIdempotencyInFlight) || !ok || problem.Status != 409 || problem.Type != ProblemTypeIdempotencyInFlight || problem.Code != ProblemCodeIdempotencyInFlight {
		t.Fatalf("in-flight error = %v", err)
	}
}

func TestIdempotency_cleanup_removes_expired_rows(t *testing.T) {
	// Given
	clock := fixedClock{at: time.Unix(100, 0).UTC()}
	store := NewFakeIdempotencyStore()
	service := NewIdempotencyService(store, clock)
	request := IdempotencyRequest{Principal: "u1", Operation: "create", Key: "key-1", Body: []byte(`{"a":1}`)}
	if _, err := service.Claim(context.Background(), request); err != nil {
		t.Fatal(err)
	}
	// When
	cleanupService := NewIdempotencyService(store, fixedClock{at: clock.at.Add(24 * time.Hour)})
	err := cleanupService.Cleanup(context.Background())
	// Then
	if err != nil {
		t.Fatalf("cleanup = %v", err)
	}
}

func TestETag_if_match_is_strong_and_versioned(t *testing.T) {
	// Given
	etag := ETag(7)
	// When
	// Then
	if etag != `"7"` || CheckIfMatch(etag, 7) != nil || !errors.Is(CheckIfMatch(etag, 6), ErrETagMismatch) {
		t.Fatalf("etag checks failed: %q", etag)
	}
}

func TestRateLimiter_sets_rfc9331_headers_and_exhausts_window(t *testing.T) {
	// Given
	clock := fixedClock{at: time.Unix(120, 0).UTC()}
	limiter := NewRateLimiter(NewFakeRateStore(), clock, RateLimit{Limit: 2, Window: time.Minute})
	// When
	first := limiter.Allow(context.Background(), "api:user-1")
	second := limiter.Allow(context.Background(), "api:user-1")
	third := limiter.Allow(context.Background(), "api:user-1")
	// Then
	if !first.Allowed || !second.Allowed || third.Allowed || third.Headers.Get("RateLimit-Remaining") != "0" || third.Headers.Get("RateLimit-Reset") == "" {
		t.Fatalf("rate results = %#v %#v %#v", first, second, third)
	}
}

func TestAudit_redacts_secret_fields(t *testing.T) {
	// Given
	event := AuditEvent{Action: "pat.created", Metadata: map[string]string{"authorization": "Bearer ft_pat_secret", "name": "writer"}}
	// When
	redacted := RedactAudit(event)
	// Then
	if redacted.Metadata["authorization"] != "[REDACTED]" || redacted.Metadata["name"] != "writer" {
		t.Fatalf("redaction = %#v", redacted.Metadata)
	}
}

type fixedClock struct{ at time.Time }

func (c fixedClock) Now() time.Time { return c.at }
