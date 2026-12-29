-- +goose Up
ALTER TABLE fuel_entries
    DROP CONSTRAINT fuel_entries_vehicle_mode_check,
    DROP CONSTRAINT fuel_entries_vehicle_input_ck,
    DROP CONSTRAINT fuel_entries_fill_status_ck,
    ADD CONSTRAINT fuel_entries_vehicle_mode_check CHECK (vehicle_mode IN ('odometer', 'trip', 'none')),
    ADD CONSTRAINT fuel_entries_vehicle_input_ck CHECK (
        (vehicle_mode = 'none' AND distance_input IS NULL AND distance_unit IS NULL) OR
        -- Preserve legacy odometer readings with an unknown unit.
        (vehicle_mode = 'odometer' AND distance_input IS NOT NULL AND distance_input > 0) OR
        (vehicle_mode = 'trip' AND distance_input IS NOT NULL AND distance_input > 0 AND distance_unit IS NOT NULL)
    ),
    ADD CONSTRAINT fuel_entries_fill_status_ck CHECK (
        (fill_status IN ('full', 'partial') AND volume IS NOT NULL AND volume > 0) OR
        (fill_status = 'missed' AND volume IS NULL AND unit_price IS NULL AND currency IS NULL)
    );

ALTER TABLE vehicle_calculation_epochs
    DROP CONSTRAINT vehicle_calculation_epochs_mode_check,
    ADD CONSTRAINT vehicle_calculation_epochs_mode_check CHECK (mode IN ('odometer', 'trip', 'none'));

UPDATE vehicles SET nickname = name WHERE btrim(nickname) = '';
UPDATE vehicles SET name = nickname WHERE name <> nickname;

INSERT INTO vehicle_calculation_epochs (id, vehicle_id, user_id, mode, started_at)
SELECT gen_random_uuid(), v.id, v.user_id, v.mode, v.tracking_epoch_started_at
FROM vehicles v
WHERE NOT EXISTS (SELECT FROM vehicle_calculation_epochs e WHERE e.vehicle_id = v.id);

-- Match [started_at, ended_at). Only fills predating all epochs may use the first one.
UPDATE fuel_entries f
SET epoch_id = COALESCE((
    SELECT e.id FROM vehicle_calculation_epochs e
    WHERE e.vehicle_id = f.vehicle_id AND e.user_id = f.user_id
      AND e.started_at <= f.occurred_at
      AND (e.ended_at IS NULL OR f.occurred_at < e.ended_at)
    ORDER BY e.started_at DESC, e.id LIMIT 1
), (
    SELECT CASE WHEN f.occurred_at < e.started_at THEN e.id END
    FROM vehicle_calculation_epochs e
    WHERE e.vehicle_id = f.vehicle_id AND e.user_id = f.user_id
    ORDER BY e.started_at, e.id LIMIT 1
))
WHERE f.epoch_id IS NULL;

CREATE INDEX idempotency_responses_expires_idx ON idempotency_responses (expires_at);
ALTER TABLE users DROP COLUMN display_name;
ALTER TABLE sessions DROP COLUMN last_seen_at;
ALTER TABLE vehicles DROP COLUMN tracking_epoch_started_at;
ALTER TABLE auth_rate_limit_windows DROP COLUMN blocked_until;
ALTER TABLE audit_events DROP COLUMN request_id;

-- +goose Down
-- Refuse incompatible fills instead of deleting measurements on downgrade.
ALTER TABLE fuel_entries
    DROP CONSTRAINT fuel_entries_vehicle_mode_check,
    DROP CONSTRAINT fuel_entries_vehicle_input_ck,
    DROP CONSTRAINT fuel_entries_fill_status_ck,
    ADD CONSTRAINT fuel_entries_vehicle_mode_check CHECK (vehicle_mode IN ('odometer', 'none')),
    ADD CONSTRAINT fuel_entries_vehicle_input_ck CHECK (
        (vehicle_mode = 'none' AND distance_input IS NULL AND distance_unit IS NULL) OR
        (vehicle_mode = 'odometer' AND distance_input IS NOT NULL AND distance_input > 0 AND distance_unit IN ('km', 'mi'))
    ),
    ADD CONSTRAINT fuel_entries_fill_status_ck CHECK (
        (fill_status IN ('full', 'partial') AND volume IS NOT NULL AND volume > 0 AND distance_input IS NOT NULL AND distance_input > 0) OR
        (fill_status = 'missed' AND volume IS NULL AND unit_price IS NULL AND currency IS NULL)
    );

ALTER TABLE users ADD COLUMN display_name text;
ALTER TABLE sessions ADD COLUMN last_seen_at timestamptz NOT NULL DEFAULT now();
ALTER TABLE vehicles ADD COLUMN tracking_epoch_started_at timestamptz NOT NULL DEFAULT now();
UPDATE vehicles v SET tracking_epoch_started_at = COALESCE(
    (SELECT min(started_at) FROM vehicle_calculation_epochs WHERE vehicle_id = v.id), v.created_at
);
UPDATE fuel_entries SET epoch_id = NULL WHERE epoch_id IN (SELECT id FROM vehicle_calculation_epochs WHERE mode = 'none');
DELETE FROM vehicle_calculation_epochs WHERE mode = 'none';
ALTER TABLE vehicle_calculation_epochs
    DROP CONSTRAINT vehicle_calculation_epochs_mode_check,
    ADD CONSTRAINT vehicle_calculation_epochs_mode_check CHECK (mode IN ('odometer', 'trip'));
ALTER TABLE auth_rate_limit_windows ADD COLUMN blocked_until timestamptz;
ALTER TABLE audit_events ADD COLUMN request_id uuid;
DROP INDEX idempotency_responses_expires_idx;
