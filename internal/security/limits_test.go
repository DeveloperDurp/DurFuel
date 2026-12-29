package security_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"gitlab.com/fueltracker/fueltracker/internal/security"
	"gitlab.com/fueltracker/fueltracker/internal/security/securitytest"
)

func TestPAT_uses_v4_UUIDs(t *testing.T) {
	service := security.NewPATService(securitytest.NewPATStore(), fixedClock{})
	for range 8 {
		issued, err := service.Issue(t.Context(), security.PATIssue{Principal: "user", Name: "test", Scopes: []security.Scope{security.ScopeStatsRead}})
		require.NoError(t, err)
		id, err := uuid.Parse(issued.Record.ID)
		require.NoError(t, err)
		require.Equal(t, uuid.Version(4), id.Version())
		require.Equal(t, uuid.RFC4122, id.Variant())
	}
}

type rateStore struct {
	err   error
	start time.Time
}

func (s rateStore) ConsumeRate(context.Context, string, time.Time, security.RateLimit) (security.RateWindow, error) {
	return security.RateWindow{Count: 1, StartedAt: s.start}, s.err
}

func TestRateLimiter_rounds_only_positive_durations_up(t *testing.T) {
	now := time.Unix(100, 0)
	for _, tc := range []struct {
		want      string
		remaining time.Duration
	}{
		{"0", -time.Millisecond}, {"0", 0}, {"1", time.Millisecond}, {"1", time.Second}, {"2", time.Second + 1},
	} {
		limiter := security.NewRateLimiter(rateStore{start: now.Add(tc.remaining - time.Minute)}, fixedClock{at: now}, security.RateLimit{Limit: 1, Window: time.Minute})
		result, err := limiter.Allow(t.Context(), "api:test")
		require.NoError(t, err)
		require.Equal(t, tc.want, result.Headers.Get("RateLimit-Reset"), "remaining %s", tc.remaining)
	}
}

func TestRateLimiter_propagates_store_context_and_validation_errors(t *testing.T) {
	failed := errors.New("unavailable")
	limiter := security.NewRateLimiter(rateStore{err: failed}, fixedClock{}, security.RateLimit{Limit: 1, Window: time.Minute})
	result, err := limiter.Allow(t.Context(), "api:test")
	require.ErrorIs(t, err, failed)
	require.False(t, result.Allowed)
	require.Empty(t, result.Headers)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err = limiter.Allow(ctx, "api:test")
	require.ErrorIs(t, err, context.Canceled)
	_, err = limiter.Allow(t.Context(), " ")
	require.ErrorIs(t, err, security.ErrRateSubjectInvalid)
	_, err = security.NewRateLimiter(rateStore{}, fixedClock{}, security.RateLimit{}).Allow(t.Context(), "api:test")
	require.Error(t, err)
}
