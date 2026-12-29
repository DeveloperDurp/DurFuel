package integration

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"

	"gitlab.com/fueltracker/fueltracker/internal/store"
)

type storeFixture struct { //nolint:govet // UUID fixtures are kept together for readable ownership assertions.
	pool                  *store.Store
	owner, other, vehicle uuid.UUID
	shutdown              func() error
}

func newStoreFixture(t *testing.T) *storeFixture {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	t.Cleanup(cancel)
	container, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{ContainerRequest: testcontainers.ContainerRequest{Image: "postgres:16-alpine", ExposedPorts: []string{"5432/tcp"}, Env: map[string]string{"POSTGRES_DB": "fueltracker", "POSTGRES_USER": "fueltracker", "POSTGRES_PASSWORD": "password"}, WaitingFor: wait.ForListeningPort("5432/tcp").WithStartupTimeout(time.Minute)}, Started: true})
	require.NoError(t, err)
	host, err := container.Host(ctx)
	require.NoError(t, err)
	port, err := container.MappedPort(ctx, "5432/tcp")
	require.NoError(t, err)
	dsn := fmt.Sprintf("postgres://fueltracker:password@%s/fueltracker?sslmode=disable", host+":"+port.Port())
	var shutdownOnce sync.Once
	var shutdownErr error
	shutdown := func() error {
		shutdownOnce.Do(func() { shutdownErr = container.Terminate(context.Background()) })
		return shutdownErr
	}
	t.Cleanup(func() { require.NoError(t, shutdown()) })
	database, err := sql.Open("pgx", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, database.Close()) })
	require.Eventually(t, func() bool { return database.PingContext(ctx) == nil }, time.Minute, 250*time.Millisecond)
	_, file, _, ok := runtime.Caller(0)
	require.True(t, ok)
	require.NoError(t, goose.SetDialect("postgres"))
	require.NoError(t, goose.Up(database, filepath.Join(filepath.Dir(file), "..", "..", "db", "migrations")))
	p, err := store.NewPool(ctx, dsn)
	require.NoError(t, err)
	t.Cleanup(p.Close)
	owner, other, vehicle := uuid.New(), uuid.New(), uuid.New()
	_, err = p.Exec(ctx, "INSERT INTO users (id,email,password_hash) VALUES ($1,$2,'hash'),($3,$4,'hash')", owner, "one@example.com", other, "two@example.com")
	require.NoError(t, err)
	return &storeFixture{pool: store.New(p), owner: owner, other: other, vehicle: vehicle, shutdown: shutdown}
}

func (f *storeFixture) createVehicle(t *testing.T, name string) store.VehicleProfile {
	t.Helper()
	profile, err := f.pool.CreateVehicleProfile(t.Context(), store.VehicleProfile{
		ID: f.vehicle, UserID: f.owner, Nickname: name, Mode: "odometer", FuelType: "liquid",
		Currency: "USD", DistanceUnit: "km", VolumeUnit: "l", EconomyUnit: "distance_per_volume", Timezone: "UTC",
	}, store.CalculationEpoch{
		ID: uuid.New(), VehicleID: f.vehicle, UserID: f.owner, Mode: "odometer", StartedAt: fixedIntegrationClock(),
	})
	require.NoError(t, err)
	return profile
}
