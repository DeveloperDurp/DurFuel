package integration

import (
	"database/sql"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/require"
)

func TestMigrations(t *testing.T) {
	ctx := t.Context()
	db, migrationsDir, _, _ := startPostgresDB(t)
	require.NoError(t, goose.Up(db, migrationsDir))
	require.NoError(t, goose.Up(db, migrationsDir))

	var migrationCount int
	require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM goose_db_version WHERE is_applied").Scan(&migrationCount))
	require.Positive(t, migrationCount)

	var tableCount int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT count(*) FROM information_schema.tables WHERE table_schema = 'public' AND table_name = 'fuel_entries'`).Scan(&tableCount))
	require.Equal(t, 1, tableCount)

	_, err := db.ExecContext(ctx, `
		INSERT INTO users (id, email, password_hash) VALUES ('00000000-0000-0000-0000-000000000001', 'owner@example.com', 'hash');
		INSERT INTO vehicles (id, user_id, name, mode) VALUES ('00000000-0000-0000-0000-000000000002', '00000000-0000-0000-0000-000000000001', 'Truck', 'odometer');
		INSERT INTO users (id, email, password_hash) VALUES ('00000000-0000-0000-0000-000000000006', 'other@example.com', 'hash');
		INSERT INTO vehicles (id, user_id, name, mode) VALUES ('00000000-0000-0000-0000-000000000007', '00000000-0000-0000-0000-000000000006', 'Other truck', 'odometer');
	`)
	require.NoError(t, err)

	_, err = db.ExecContext(ctx, `INSERT INTO users (id, email, password_hash) VALUES ('00000000-0000-0000-0000-000000000005', 'OWNER@example.com', 'hash')`)
	requireConstraint(t, err, "users_email_normalized_uq")

	_, err = db.ExecContext(ctx, `
		INSERT INTO fuel_entries (id, user_id, vehicle_id, occurred_at, fill_status, vehicle_mode, distance_input, distance_unit, volume, volume_unit, unit_price, currency) VALUES ('00000000-0000-0000-0000-000000000008', '00000000-0000-0000-0000-000000000001', '00000000-0000-0000-0000-000000000002', now(), 'full', 'odometer', 10, 'km', 1, 'l', 1.20, 'ZZZ');
	`)
	requireConstraint(t, err, "fuel_entries_currency_iso4217_ck")

	_, err = db.ExecContext(ctx, `
		INSERT INTO fuel_entries (id, user_id, vehicle_id, occurred_at, fill_status, vehicle_mode, distance_input, distance_unit, volume, volume_unit, unit_price, currency) VALUES ('00000000-0000-0000-0000-000000000009', '00000000-0000-0000-0000-000000000001', '00000000-0000-0000-0000-000000000002', now(), 'full', 'odometer', 10, 'km', 1, 'banana', 1.20, 'USD');
	`)
	requireConstraint(t, err, "fuel_entries_volume_unit_ck")

	_, err = db.ExecContext(ctx, `
		INSERT INTO fuel_entries (id, user_id, vehicle_id, occurred_at, fill_status, vehicle_mode, distance_input, distance_unit, volume, volume_unit, unit_price, currency) VALUES ('00000000-0000-0000-0000-000000000011', '00000000-0000-0000-0000-000000000001', '00000000-0000-0000-0000-000000000002', now(), 'full', 'odometer', 10, 'banana', 1, 'l', 1.20, 'USD');
	`)
	requireConstraint(t, err, "fuel_entries_distance_unit_ck")

	_, err = db.ExecContext(ctx, `
		INSERT INTO fuel_entries (id, user_id, vehicle_id, occurred_at, fill_status, vehicle_mode, distance_input, distance_unit, volume, volume_unit, unit_price, currency) VALUES ('00000000-0000-0000-0000-000000000010', '00000000-0000-0000-0000-000000000001', '00000000-0000-0000-0000-000000000007', now(), 'full', 'odometer', 10, 'km', 1, 'l', 1.20, 'USD');
	`)
	requireConstraint(t, err, "fuel_entries_vehicle_owner_fk")

	_, err = db.ExecContext(ctx, `
		INSERT INTO fuel_entries (id, user_id, vehicle_id, occurred_at, fill_status, vehicle_mode, distance_input, distance_unit, volume, volume_unit, unit_price, currency) VALUES ('00000000-0000-0000-0000-000000000003', '00000000-0000-0000-0000-000000000001', '00000000-0000-0000-0000-000000000002', now(), 'partial', 'odometer', 10, 'km', NULL, NULL, 1.20, 'USD');
	`)
	requireConstraint(t, err, "fuel_entries_fill_status_ck")

	_, err = db.ExecContext(ctx, `
		INSERT INTO fuel_entries (id, user_id, vehicle_id, occurred_at, fill_status, vehicle_mode, distance_input, distance_unit, volume, volume_unit) VALUES ('00000000-0000-0000-0000-000000000004', '00000000-0000-0000-0000-000000000001', '00000000-0000-0000-0000-000000000002', now(), 'missed', 'odometer', 10, 'km', 1, 'l');
	`)
	requireConstraint(t, err, "fuel_entries_fill_status_ck")

	_, err = db.ExecContext(ctx, "DELETE FROM users WHERE id = '00000000-0000-0000-0000-000000000001'")
	requireConstraint(t, err, "vehicles_user_id_fkey")
	checkPopulatedMigrations(t, db, migrationsDir)
}

func requireConstraint(t *testing.T, err error, name string) {
	t.Helper()
	var pgErr *pgconn.PgError
	require.ErrorAs(t, err, &pgErr)
	require.Equal(t, name, pgErr.ConstraintName)
}

func checkPopulatedMigrations(t *testing.T, db *sql.DB, dir string) {
	t.Helper()
	ctx := t.Context()
	require.NoError(t, goose.DownTo(db, dir, 202608230006))
	_, err := db.ExecContext(ctx, `
		INSERT INTO idempotency_responses (id,user_id,idempotency_key,request_hash,status_code,response_body,expires_at)
		SELECT gen_random_uuid(),id,'complete','hash',201,'{"name":"café"}',now()+interval '1 day'
		FROM users WHERE email='owner@example.com';
		INSERT INTO fuel_entries (id,user_id,vehicle_id,occurred_at,fill_status,vehicle_mode,distance_input,distance_unit,volume)
		SELECT gen_random_uuid(),user_id,id,'2020-01-01','full',mode,10,'km',1 FROM vehicles;
		UPDATE vehicles SET mode='none' WHERE name='Other truck';`)
	require.NoError(t, err)
	require.NoError(t, goose.UpTo(db, dir, 202608230009))
	_, err = db.ExecContext(ctx, `
		UPDATE vehicles SET nickname='Renamed' WHERE name='Truck';
		INSERT INTO vehicle_calculation_epochs (id,user_id,vehicle_id,mode,started_at,ended_at)
		SELECT gen_random_uuid(),user_id,id,mode,'2021-01-01','2021-12-31' FROM vehicles WHERE name='Truck';
		INSERT INTO vehicle_calculation_epochs (id,user_id,vehicle_id,mode,started_at)
		SELECT gen_random_uuid(),user_id,id,mode,'2022-01-01' FROM vehicles WHERE name='Truck';
		INSERT INTO idempotency_responses (id,user_id,idempotency_key,request_hash,expires_at)
		SELECT gen_random_uuid(),id,'pending','hash',now() FROM users;`)
	require.NoError(t, err)
	require.NoError(t, goose.UpTo(db, dir, 202612290010))
	// Old writers could still insert unlinked fills after the first epoch backfill.
	_, err = db.ExecContext(ctx, `
		INSERT INTO fuel_entries (id,user_id,vehicle_id,occurred_at,fill_status,vehicle_mode,distance_input,distance_unit,volume)
		SELECT gen_random_uuid(),user_id,id,filled_at,'full',mode,10,'km',1
		FROM vehicles CROSS JOIN unnest(ARRAY['2021-06-01','2021-12-31','2022-01-01','2023-01-01']::timestamptz[]) AS filled_at
		WHERE name='Truck'`)
	require.NoError(t, err)
	require.NoError(t, goose.Up(db, dir))

	var actual, expected string
	require.NoError(t, db.QueryRowContext(ctx, `
		SELECT array_agg(f.epoch_id ORDER BY f.occurred_at)::text,
		       ARRAY[early.id, early.id, NULL, late.id, late.id]::text
		FROM fuel_entries f
		JOIN vehicle_calculation_epochs early ON early.vehicle_id=f.vehicle_id AND early.started_at='2021-01-01'
		JOIN vehicle_calculation_epochs late ON late.vehicle_id=f.vehicle_id AND late.started_at='2022-01-01'
		GROUP BY early.id, late.id`).Scan(&actual, &expected))
	require.Equal(t, expected, actual, "backdated, first epoch, gap, rollover boundary, later fill")

	var count int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT count(*) FROM fuel_entries f
		JOIN vehicles v ON f.vehicle_id=v.id JOIN vehicle_calculation_epochs e ON f.epoch_id=e.id
		WHERE f.occurred_at='2020-01-01' AND v.name=v.nickname AND ((v.nickname='Renamed' AND e.started_at='2021-01-01')
			OR (v.nickname='Other truck' AND e.mode='none'))`).Scan(&count))
	require.Equal(t, 2, count)
	require.NoError(t, db.QueryRowContext(ctx, `SELECT count(*) FROM information_schema.columns
		WHERE table_schema='public' AND column_name IN
		('display_name','last_seen_at','tracking_epoch_started_at','blocked_until','request_id')`).Scan(&count))
	require.Zero(t, count)

	require.NoError(t, goose.DownTo(db, dir, 202608230006))
	var body string
	require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*),max(response_body::text) FROM idempotency_responses").Scan(&count, &body))
	require.Equal(t, 1, count)
	require.JSONEq(t, `{"name":"café"}`, body)
	require.NoError(t, goose.Up(db, dir))
}
