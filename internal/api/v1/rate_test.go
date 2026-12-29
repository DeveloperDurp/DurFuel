package v1

import (
	"context"
	"errors"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"gitlab.com/fueltracker/fueltracker/internal/security"
)

type failedRateStore struct{}

func (failedRateStore) ConsumeRate(context.Context, string, time.Time, security.RateLimit) (security.RateWindow, error) {
	return security.RateWindow{}, errors.New("private backend details")
}

func TestMountedAPI_rate_store_failure_is_not_quota_exhaustion(t *testing.T) {
	limiter := security.NewRateLimiter(failedRateStore{}, e2eClock{}, security.RateLimit{Limit: 1, Window: time.Minute})
	server, token, _ := newMountedE2EServer(t, &limiter, 5*time.Second)
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, server.URL+"/api/v1/vehicles", nil)
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer "+token)
	response, err := server.Client().Do(req)
	require.NoError(t, err)
	defer func() { require.NoError(t, response.Body.Close()) }()
	body, err := io.ReadAll(response.Body)
	require.NoError(t, err)
	t.Logf("GET /api/v1/vehicles: %d, Content-Type=%q, RateLimit-Limit=%q, body=%s", response.StatusCode, response.Header.Get("Content-Type"), response.Header.Get("RateLimit-Limit"), body)
	require.Equal(t, http.StatusServiceUnavailable, response.StatusCode)
	require.Equal(t, "application/problem+json", response.Header.Get("Content-Type"))
	require.Empty(t, response.Header.Get("RateLimit-Limit"))
	require.Contains(t, string(body), "rate-limit-unavailable")
	require.NotContains(t, string(body), "private backend details")
}
