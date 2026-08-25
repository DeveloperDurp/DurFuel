package integration

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
)

func TestMigrations(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	t.Cleanup(cancel)

	container, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{
		ContainerRequest: testcontainers.ContainerRequest{
			Image:        "postgres:16-alpine",
			ExposedPorts: []string{"5432/tcp"},
			Env: map[string]string{
				"POSTGRES_DB":       "fueltracker",
				"POSTGRES_USER":     "fueltracker",
				"POSTGRES_PASSWORD": "password",
			},
			WaitingFor: wait.ForListeningPort("5432/tcp").WithStartupTimeout(time.Minute),
		},
		Started: true,
	})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, container.Terminate(context.Background())) })

	host, err := container.Host(ctx)
	require.NoError(t, err)
	port, err := container.MappedPort(ctx, "5432/tcp")
	require.NoError(t, err)

	db, err := sql.Open("pgx", fmt.Sprintf("postgres://fueltracker:password@%s/%s?sslmode=disable", host+":"+port.Port(), "fueltracker"))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	require.Eventually(t, func() bool { return db.PingContext(ctx) == nil }, time.Minute, 250*time.Millisecond)

	_, currentFile, _, ok := runtime.Caller(0)
	require.True(t, ok)
	migrationsDir := filepath.Join(filepath.Dir(currentFile), "..", "..", "db", "migrations")
	require.NoError(t, goose.SetDialect("postgres"))
	require.NoError(t, goose.Up(db, migrationsDir))
	require.NoError(t, goose.Up(db, migrationsDir))

	var migrationCount int
	require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM goose_db_version WHERE is_applied").Scan(&migrationCount))
	require.Positive(t, migrationCount)

	var tableCount int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT count(*) FROM information_schema.tables WHERE table_schema = 'public' AND table_name = 'fuel_entries'`).Scan(&tableCount))
	require.Equal(t, 1, tableCount)

	_, err = db.ExecContext(ctx, `
		INSERT INTO users (id, email, password_hash) VALUES ('00000000-0000-0000-0000-000000000001', 'owner@example.com', 'hash');
		INSERT INTO vehicles (id, user_id, name, mode) VALUES ('00000000-0000-0000-0000-000000000002', '00000000-0000-0000-0000-000000000001', 'Truck', 'odometer');
		INSERT INTO users (id, email, password_hash) VALUES ('00000000-0000-0000-0000-000000000006', 'other@example.com', 'hash');
		INSERT INTO vehicles (id, user_id, name, mode) VALUES ('00000000-0000-0000-0000-000000000007', '00000000-0000-0000-0000-000000000006', 'Other truck', 'odometer');
	`)
	require.NoError(t, err)

	_, err = db.ExecContext(ctx, `INSERT INTO users (id, email, password_hash) VALUES ('00000000-0000-0000-0000-000000000005', 'OWNER@example.com', 'hash')`)
	require.Error(t, err)
	require.Contains(t, err.Error(), "users_email_normalized_uq")

	_, err = db.ExecContext(ctx, `
		INSERT INTO fuel_entries (id, user_id, vehicle_id, occurred_at, fill_status, vehicle_mode, distance_input, distance_unit, volume, volume_unit, unit_price, currency) VALUES ('00000000-0000-0000-0000-000000000008', '00000000-0000-0000-0000-000000000001', '00000000-0000-0000-0000-000000000002', now(), 'full', 'odometer', 10, 'km', 1, 'l', 1.20, 'ZZZ');
	`)
	require.Error(t, err)
	require.Contains(t, err.Error(), "fuel_entries_currency_iso4217_ck")

	_, err = db.ExecContext(ctx, `
		INSERT INTO fuel_entries (id, user_id, vehicle_id, occurred_at, fill_status, vehicle_mode, distance_input, distance_unit, volume, volume_unit, unit_price, currency) VALUES ('00000000-0000-0000-0000-000000000009', '00000000-0000-0000-0000-000000000001', '00000000-0000-0000-0000-000000000002', now(), 'full', 'odometer', 10, 'km', 1, 'banana', 1.20, 'USD');
	`)
	require.Error(t, err)
	require.Contains(t, err.Error(), "fuel_entries_volume_unit_ck")

	_, err = db.ExecContext(ctx, `
		INSERT INTO fuel_entries (id, user_id, vehicle_id, occurred_at, fill_status, vehicle_mode, distance_input, distance_unit, volume, volume_unit, unit_price, currency) VALUES ('00000000-0000-0000-0000-000000000011', '00000000-0000-0000-0000-000000000001', '00000000-0000-0000-0000-000000000002', now(), 'full', 'odometer', 10, 'banana', 1, 'l', 1.20, 'USD');
	`)
	require.Error(t, err)
	require.Contains(t, err.Error(), "fuel_entries_distance_unit_ck")

	_, err = db.ExecContext(ctx, `
		INSERT INTO fuel_entries (id, user_id, vehicle_id, occurred_at, fill_status, vehicle_mode, distance_input, distance_unit, volume, volume_unit, unit_price, currency) VALUES ('00000000-0000-0000-0000-000000000010', '00000000-0000-0000-0000-000000000001', '00000000-0000-0000-0000-000000000007', now(), 'full', 'odometer', 10, 'km', 1, 'l', 1.20, 'USD');
	`)
	require.Error(t, err)
	require.Contains(t, err.Error(), "fuel_entries_vehicle_owner_fk")

	_, err = db.ExecContext(ctx, `
		INSERT INTO fuel_entries (id, user_id, vehicle_id, occurred_at, fill_status, vehicle_mode, distance_input, distance_unit, volume, volume_unit, unit_price, currency) VALUES ('00000000-0000-0000-0000-000000000003', '00000000-0000-0000-0000-000000000001', '00000000-0000-0000-0000-000000000002', now(), 'partial', 'odometer', 10, 'km', 0, 'liter', 1.20, 'USD');
	`)
	require.Error(t, err)
	require.Contains(t, err.Error(), "fuel_entries_fill_status_ck")

	_, err = db.ExecContext(ctx, `
		INSERT INTO fuel_entries (id, user_id, vehicle_id, occurred_at, fill_status, vehicle_mode, volume, volume_unit) VALUES ('00000000-0000-0000-0000-000000000004', '00000000-0000-0000-0000-000000000001', '00000000-0000-0000-0000-000000000002', now(), 'missed', 'odometer', 1, 'liter');
	`)
	require.Error(t, err)
	require.Contains(t, err.Error(), "fuel_entries_fill_status_ck")

	_, err = db.ExecContext(ctx, "DELETE FROM users WHERE id = '00000000-0000-0000-0000-000000000001'")
	require.Error(t, err)
	require.Contains(t, err.Error(), "violates foreign key constraint")
}
