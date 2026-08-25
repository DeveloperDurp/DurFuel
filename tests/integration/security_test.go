package integration

import (
	"bytes"
	"context"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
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
	results := make(chan security.IdempotencyResult, workers)
	var group sync.WaitGroup
	// When
	for range workers {
		group.Add(1)
		go func() {
			defer group.Done()
			claim, err := service.Claim(context.Background(), request)
			results <- security.IdempotencyResult{Result: claim, Err: err}
		}()
	}
	group.Wait()
	close(results)
	ownerCount := 0
	for result := range results {
		if result.Err != nil {
			problem, ok := security.ProblemFor(result.Err)
			require.ErrorIs(t, result.Err, security.ErrIdempotencyInFlight)
			require.True(t, ok)
			require.Equal(t, 409, problem.Status)
			require.Equal(t, security.ProblemTypeIdempotencyInFlight, problem.Type)
			require.Equal(t, security.ProblemCodeIdempotencyInFlight, problem.Code)
			continue
		}
		if result.Result.Owner {
			ownerCount++
			_, err := fixture.pool.CreateVehicle(context.Background(), store.Vehicle{
				ID: uuid.New(), UserID: fixture.owner, Name: "Concurrent", Mode: "odometer",
			})
			require.NoError(t, err)
			require.NoError(t, service.Complete(context.Background(), request, security.IdempotencyResponse{
				Status: http.StatusCreated, Body: []byte(`{"id":"persisted"}`),
				Headers: http.Header{"Location": []string{"/api/v1/vehicles/persisted"}},
			}))
		}
	}
	// Then
	require.Equal(t, 1, ownerCount)
	vehicles, err := fixture.pool.ListVehicles(context.Background(), fixture.owner, 50)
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

func TestPostgresSecurityAdapters_persistPATRateAndRedactedAudit(t *testing.T) {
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
	limiter := security.NewRateLimiter(fixture.pool, clock.System{}, security.RateLimit{Limit: 1, Window: time.Minute})
	first := limiter.Allow(ctx, "api:"+fixture.owner.String())
	second := limiter.Allow(ctx, "api:"+fixture.owner.String())
	require.True(t, first.Allowed)
	require.False(t, second.Allowed)
	require.Equal(t, "0", second.Headers.Get("RateLimit-Remaining"))
	require.NoError(t, security.RecordAudit(ctx, fixture.pool, security.AuditEvent{
		Principal: fixture.owner.String(), Action: "pat.verify", EntityType: "pat",
		Metadata: map[string]string{"authorization": "Bearer " + token, "safe": "ok"},
	}))
	// Then
	audits, err := fixture.pool.ListAudits(ctx, fixture.owner, nil, 10)
	require.NoError(t, err)
	require.Len(t, audits, 1)
	require.NotContains(t, string(audits[0].Metadata), token)
	require.Contains(t, string(audits[0].Metadata), "REDACTED")
}
