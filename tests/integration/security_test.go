package integration

import (
	"bytes"
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"gitlab.com/fueltracker/fueltracker/internal/clock"
	"gitlab.com/fueltracker/fueltracker/internal/security"
	"gitlab.com/fueltracker/fueltracker/internal/store"
)

func TestPostgresIdempotency_20ConcurrentCreatesPersistOneResource(t *testing.T) {
	// Given
	fixture := newStoreFixture(t)
	service := security.NewIdempotencyService(fixture.pool, clock.System{})
	request := security.IdempotencyRequest{
		Principal: fixture.owner.String(), Operation: "vehicle.create", Key: "integration-key-20",
		Body: []byte(`{"name":"Concurrent","mode":"odometer"}`),
	}
	const workers = 24
	type claimResult struct {
		Err    error
		Result security.IdempotencyClaim
	}
	results := make(chan claimResult, workers)
	var group sync.WaitGroup
	// When
	for range workers {
		group.Add(1)
		go func() {
			defer group.Done()
			claim, err := service.Claim(context.Background(), request)
			results <- claimResult{Result: claim, Err: err}
		}()
	}
	group.Wait()
	close(results)
	ownerCount, inFlightCount := 0, 0
	for result := range results {
		if result.Err != nil {
			inFlightCount++
			problem, ok := security.ProblemFor(result.Err)
			require.ErrorIs(t, result.Err, security.ErrIdempotencyInFlight)
			require.True(t, ok)
			require.Equal(t, 409, problem.Status)
			require.Equal(t, security.ProblemTypeIdempotencyInFlight, problem.Type)
			require.Equal(t, security.ProblemCodeIdempotencyInFlight, problem.Code)
			continue
		}
		require.True(t, result.Result.Owner)
		ownerCount++
		fixture.createVehicle(t, "Concurrent")
		require.NoError(t, service.Complete(context.Background(), result.Result, security.IdempotencyResponse{
			Status: http.StatusCreated, Body: []byte(`{"id":"persisted"}`),
			Headers: http.Header{"Location": []string{"/api/v1/vehicles/persisted"}},
		}))
	}
	// Then
	require.Equal(t, 1, ownerCount)
	require.Equal(t, workers-1, inFlightCount)
	vehicles, err := fixture.pool.ListVehicleProfiles(t.Context(), fixture.owner, false)
	require.NoError(t, err)
	require.Len(t, vehicles, 1)
	replay, err := service.Claim(context.Background(), request)
	require.NoError(t, err)
	require.False(t, replay.Owner)
	require.Equal(t, http.StatusCreated, replay.Replay.Status)
	require.True(t, bytes.Equal([]byte(`{"id":"persisted"}`), replay.Replay.Body))
	require.Equal(t, "/api/v1/vehicles/persisted", replay.Replay.Headers.Get("Location"))
	_, err = service.Claim(context.Background(), security.IdempotencyRequest{
		Principal: fixture.owner.String(), Operation: "vehicle.create", Key: request.Key,
		Body: []byte(`{"name":"Different","mode":"odometer"}`),
	})
	problem, ok := security.ProblemFor(err)
	require.ErrorIs(t, err, security.ErrIdempotencyPayloadMismatch)
	require.True(t, ok)
	require.Equal(t, 422, problem.Status)
	require.Equal(t, security.ProblemTypeIdempotencyPayloadMismatch, problem.Type)
	require.Equal(t, security.ProblemCodeIdempotencyPayloadMismatch, problem.Code)
}

func TestPostgresSecurityAdapters_persistPATAndRate(t *testing.T) {
	// Given
	fixture := newStoreFixture(t)
	ctx := context.Background()
	patService := security.NewPATService(fixture.pool, clock.System{})
	issued, err := patService.Issue(ctx, security.PATIssue{
		Principal: fixture.owner.String(), Name: "integration", Scopes: []security.Scope{security.ScopeVehiclesWrite},
	})
	require.NoError(t, err)
	token, err := issued.Reveal()
	require.NoError(t, err)
	// When
	verified, err := patService.Verify(ctx, token, security.ScopeVehiclesWrite)
	require.NoError(t, err)
	require.Equal(t, fixture.owner.String(), verified.Principal)
	require.NotEqual(t, token, issued.Record.TokenHash)
	persisted, err := fixture.pool.FindPATByHash(ctx, strings.ToUpper(issued.Record.TokenHash))
	require.NoError(t, err)
	require.Equal(t, issued.Record.TokenHash, persisted.TokenHash)
	limiter := security.NewRateLimiter(fixture.pool, clock.System{}, security.RateLimit{Limit: 1, Window: time.Minute})
	first, err := limiter.Allow(ctx, "api:"+fixture.owner.String())
	require.NoError(t, err)
	second, err := limiter.Allow(ctx, "api:"+fixture.owner.String())
	require.NoError(t, err)
	require.True(t, first.Allowed)
	require.False(t, second.Allowed)
	require.Equal(t, "0", second.Headers.Get("RateLimit-Remaining"))
	at := time.Now().UTC().Add(time.Second)
	require.ErrorIs(t, fixture.pool.RevokePATForOwner(ctx, fixture.other.String(), issued.Record.ID, at), store.ErrNotFound)
	require.NoError(t, fixture.pool.RevokePATForOwner(ctx, fixture.owner.String(), issued.Record.ID, at))
}
