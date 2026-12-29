package security_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"gitlab.com/fueltracker/fueltracker/internal/security"
	"gitlab.com/fueltracker/fueltracker/internal/security/securitytest"
)

func TestPAT_issue_reveals_once_and_verifies_scopes(t *testing.T) {
	// Given
	store := securitytest.NewPATStore()
	service := security.NewPATService(store, fixedClock{at: time.Date(2026, 8, 23, 0, 0, 0, 0, time.UTC)})
	// When
	issued, err := service.Issue(t.Context(), security.PATIssue{Principal: "user-1", Name: "writer", Scopes: []security.Scope{security.ScopeVehiclesWrite}, ExpiresAt: time.Time{}})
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
	if _, err = issued.Reveal(); !errors.Is(err, security.ErrPATRevealed) {
		t.Fatalf("second Reveal() error = %v", err)
	}
	verified, err := service.Verify(t.Context(), token, security.ScopeVehiclesWrite)
	if err != nil || verified.Principal != "user-1" {
		t.Fatalf("Verify() = %#v, %v", verified, err)
	}
	if _, err = service.Verify(t.Context(), token, security.ScopeFuelEntriesWrite); err == nil {
		t.Fatal("wrong scope was accepted")
	}
}

func TestPAT_all_scopes_expiry_and_revocation(t *testing.T) {
	// Given
	now := time.Date(2026, 8, 23, 0, 0, 0, 0, time.UTC)
	store := securitytest.NewPATStore()
	service := security.NewPATService(store, fixedClock{at: now})
	for _, scope := range []security.Scope{security.ScopeVehiclesRead, security.ScopeVehiclesWrite, security.ScopeFuelEntriesRead, security.ScopeFuelEntriesWrite, security.ScopeStatsRead, security.ScopeExportsRead} {
		issued, err := service.Issue(t.Context(), security.PATIssue{Principal: "user-1", Name: "scope", Scopes: []security.Scope{scope}})
		if err != nil {
			t.Fatal(err)
		}
		token, revealErr := issued.Reveal()
		if revealErr != nil {
			t.Fatal(revealErr)
		}
		if _, err = service.Verify(t.Context(), token, scope); err != nil {
			t.Fatalf("scope %q: %v", scope, err)
		}
	}
	expired, err := service.Issue(t.Context(), security.PATIssue{Principal: "user-1", Name: "expired", Scopes: []security.Scope{security.ScopeStatsRead}, ExpiresAt: now})
	if err != nil {
		t.Fatal(err)
	}
	// When
	expiredToken, err := expired.Reveal()
	if err != nil {
		t.Fatal(err)
	}
	_, expiredErr := service.Verify(t.Context(), expiredToken, security.ScopeStatsRead)
	if err = store.RevokePATForOwner(t.Context(), expired.Record.Principal, expired.Record.ID, now); err != nil {
		t.Fatal(err)
	}
	_, revokedErr := service.Verify(t.Context(), expiredToken, security.ScopeStatsRead)
	// Then
	if !errors.Is(expiredErr, security.ErrPATExpired) || !errors.Is(revokedErr, security.ErrPATRevoked) {
		t.Fatalf("expiry/revocation = %v/%v", expiredErr, revokedErr)
	}
}

func TestIdempotency_concurrent_claims_have_one_owner(t *testing.T) {
	// Given
	store := securitytest.NewIdempotencyStore()
	service := security.NewIdempotencyService(store, fixedClock{at: time.Unix(100, 0).UTC()})
	const workers = 20
	type IdempotencyResult struct {
		Err    error
		Result security.IdempotencyClaim
	}
	results := make(chan IdempotencyResult, workers)
	var group sync.WaitGroup
	// When
	for range workers {
		group.Add(1)
		go func() {
			defer group.Done()
			result, err := service.Claim(t.Context(), security.IdempotencyRequest{Principal: "u1", Operation: "create", Key: "key-1", Body: []byte(`{"b":2,"a":1}`)})
			results <- IdempotencyResult{Result: result, Err: err}
		}()
	}
	group.Wait()
	close(results)
	// Then
	claimed := 0
	for result := range results {
		if result.Err != nil && !errors.Is(result.Err, security.ErrIdempotencyInFlight) {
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
	store := securitytest.NewIdempotencyStore()
	service := security.NewIdempotencyService(store, fixedClock{at: time.Unix(100, 0).UTC()})
	request := security.IdempotencyRequest{Principal: "u1", Operation: "create", Key: "key-1", Body: []byte(`{"a":1}`)}
	claim, err := service.Claim(t.Context(), request)
	if err != nil {
		t.Fatal(err)
	}
	response := security.IdempotencyResponse{Status: http.StatusCreated, Body: []byte(`{"id":"x"}`), Headers: http.Header{"Location": []string{"/x"}}}
	if err = service.Complete(t.Context(), claim, response); err != nil {
		t.Fatal(err)
	}
	// When
	replay, err := service.Claim(t.Context(), security.IdempotencyRequest{Principal: "u1", Operation: "create", Key: "key-1", Body: []byte("{ \"a\": 1 }")})
	// Then
	if err != nil || replay.Replay.Status != http.StatusCreated || string(replay.Replay.Body) != `{"id":"x"}` || replay.Replay.Headers.Get("Location") != "/x" {
		t.Fatalf("replay = %#v, %v", replay, err)
	}
	_, err = service.Claim(t.Context(), security.IdempotencyRequest{Principal: "u1", Operation: "create", Key: "key-1", Body: []byte(`{"a":2}`)})
	problem, ok := security.ProblemFor(err)
	if !errors.Is(err, security.ErrIdempotencyPayloadMismatch) || !ok || problem.Status != 422 || problem.Type != security.ProblemTypeIdempotencyPayloadMismatch || problem.Code != security.ProblemCodeIdempotencyPayloadMismatch {
		t.Fatalf("changed payload error = %v", err)
	}
}

func TestIdempotency_in_flight_error_exposes_conflict_mapping(t *testing.T) {
	// Given
	store := securitytest.NewIdempotencyStore()
	service := security.NewIdempotencyService(store, fixedClock{at: time.Unix(100, 0).UTC()})
	request := security.IdempotencyRequest{Principal: "u1", Operation: "create", Key: "key-1", Body: []byte(`{"a":1}`)}
	if _, err := service.Claim(t.Context(), request); err != nil {
		t.Fatal(err)
	}
	// When
	_, err := service.Claim(t.Context(), request)
	problem, ok := security.ProblemFor(err)
	// Then
	if !errors.Is(err, security.ErrIdempotencyInFlight) || !ok || problem.Status != 409 || problem.Type != security.ProblemTypeIdempotencyInFlight || problem.Code != security.ProblemCodeIdempotencyInFlight {
		t.Fatalf("in-flight error = %v", err)
	}
}

func TestETag_if_match_is_strong_and_versioned(t *testing.T) {
	request := httptest.NewRequest(http.MethodPatch, "/", nil)
	request.Header.Set("If-Match", security.ETag(7))
	if version, err := security.ParseIfMatch(request); err != nil || version != 7 || security.ETag(7) != `"7"` {
		t.Fatalf("etag parsed as %d, %v", version, err)
	}
	for _, bad := range []string{"", "7", `W/"7"`, `"07"`, `"+7"`, `"0"`} {
		request.Header.Set("If-Match", bad)
		if _, err := security.ParseIfMatch(request); !errors.Is(err, security.ErrETagMismatch) {
			t.Errorf("invalid etag %q: %v", bad, err)
		}
	}
}

func TestRateLimiter_sets_http_headers_and_exhausts_window(t *testing.T) {
	// Given
	clock := fixedClock{at: time.Unix(120, 0).UTC()}
	limiter := security.NewRateLimiter(securitytest.NewRateStore(), clock, security.RateLimit{Limit: 2, Window: time.Minute})
	// When
	first, err := limiter.Allow(t.Context(), "api:user-1")
	require.NoError(t, err)
	second, err := limiter.Allow(t.Context(), "api:user-1")
	require.NoError(t, err)
	third, err := limiter.Allow(t.Context(), "api:user-1")
	require.NoError(t, err)
	// Then
	if !first.Allowed || !second.Allowed || third.Allowed || third.Headers.Get("RateLimit-Remaining") != "0" || third.Headers.Get("RateLimit-Reset") == "" {
		t.Fatalf("rate results = %#v %#v %#v", first, second, third)
	}
}

type fixedClock struct{ at time.Time }

func (c fixedClock) Now() time.Time { return c.at }
