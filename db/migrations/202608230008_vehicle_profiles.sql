-- +goose Up
ALTER TABLE vehicles DROP CONSTRAINT vehicles_mode_check;
ALTER TABLE vehicles ADD CONSTRAINT vehicles_mode_check CHECK (mode IN ('odometer', 'trip', 'none'));
ALTER TABLE vehicles ADD COLUMN nickname text NOT NULL DEFAULT '';
ALTER TABLE vehicles ADD COLUMN make text;
ALTER TABLE vehicles ADD COLUMN model text;
ALTER TABLE vehicles ADD COLUMN model_year integer CHECK (model_year IS NULL OR model_year BETWEEN 1886 AND 2100);
ALTER TABLE vehicles ADD COLUMN fuel_type text NOT NULL DEFAULT 'liquid' CHECK (fuel_type = 'liquid');
ALTER TABLE vehicles ADD COLUMN currency char(3) NOT NULL DEFAULT 'USD';
ALTER TABLE vehicles ADD COLUMN distance_unit text NOT NULL DEFAULT 'km' CHECK (distance_unit IN ('km', 'mi'));
ALTER TABLE vehicles ADD COLUMN volume_unit text NOT NULL DEFAULT 'l' CHECK (volume_unit IN ('l', 'gal_us', 'gal_imp'));
ALTER TABLE vehicles ADD COLUMN economy_unit text NOT NULL DEFAULT 'distance_per_volume' CHECK (economy_unit IN ('distance_per_volume', 'volume_per_distance'));
ALTER TABLE vehicles ADD COLUMN timezone text NOT NULL DEFAULT 'UTC';

CREATE TABLE vehicle_calculation_epochs (
    id uuid PRIMARY KEY,
    vehicle_id uuid NOT NULL,
    user_id uuid NOT NULL,
    mode text NOT NULL CHECK (mode IN ('odometer', 'trip')),
    started_at timestamptz NOT NULL,
    ended_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (vehicle_id, user_id) REFERENCES vehicles (id, user_id) ON DELETE RESTRICT,
    UNIQUE (id, vehicle_id, user_id)
);

CREATE INDEX vehicle_epochs_vehicle_started_idx ON vehicle_calculation_epochs (vehicle_id, started_at DESC);

-- +goose Down
DROP TABLE vehicle_calculation_epochs;
ALTER TABLE vehicles DROP COLUMN timezone;
ALTER TABLE vehicles DROP COLUMN economy_unit;
ALTER TABLE vehicles DROP COLUMN volume_unit;
ALTER TABLE vehicles DROP COLUMN distance_unit;
ALTER TABLE vehicles DROP COLUMN currency;
ALTER TABLE vehicles DROP COLUMN fuel_type;
ALTER TABLE vehicles DROP COLUMN model_year;
ALTER TABLE vehicles DROP COLUMN model;
ALTER TABLE vehicles DROP COLUMN make;
ALTER TABLE vehicles DROP COLUMN nickname;
ALTER TABLE vehicles DROP CONSTRAINT vehicles_mode_check;
ALTER TABLE vehicles ADD CONSTRAINT vehicles_mode_check CHECK (mode IN ('odometer', 'none'));
