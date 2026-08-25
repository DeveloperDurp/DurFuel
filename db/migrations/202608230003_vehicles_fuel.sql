-- +goose Up
CREATE TABLE vehicles (
    id uuid PRIMARY KEY,
    user_id uuid NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    name text NOT NULL,
    mode text NOT NULL CHECK (mode IN ('odometer', 'none')),
    tracking_epoch_started_at timestamptz NOT NULL DEFAULT now(),
    archived_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1 CHECK (row_version > 0)
);

ALTER TABLE vehicles ADD CONSTRAINT vehicles_id_user_id_uq UNIQUE (id, user_id);

CREATE INDEX vehicles_user_updated_idx ON vehicles (user_id, updated_at DESC, id);

CREATE TABLE fuel_entries (
    id uuid PRIMARY KEY,
    user_id uuid NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    vehicle_id uuid NOT NULL REFERENCES vehicles(id) ON DELETE RESTRICT,
    occurred_at timestamptz NOT NULL,
    fill_status text NOT NULL CHECK (fill_status IN ('full', 'partial', 'missed')),
    vehicle_mode text NOT NULL CHECK (vehicle_mode IN ('odometer', 'none')),
    distance_input numeric(20, 6),
    distance_unit text,
    volume numeric(20, 6),
    volume_unit text,
    unit_price numeric(20, 6),
    currency char(3),
    notes text,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1 CHECK (row_version > 0),
    CONSTRAINT fuel_entries_distance_nonnegative_ck CHECK (distance_input IS NULL OR distance_input >= 0),
    CONSTRAINT fuel_entries_volume_positive_ck CHECK (volume IS NULL OR volume > 0),
    CONSTRAINT fuel_entries_unit_price_nonnegative_ck CHECK (unit_price IS NULL OR unit_price >= 0),
    CONSTRAINT fuel_entries_currency_iso4217_ck CHECK (currency IS NULL OR currency IN ('AUD', 'CAD', 'CHF', 'CNY', 'EUR', 'GBP', 'HKD', 'INR', 'JPY', 'KRW', 'NOK', 'NZD', 'SEK', 'SGD', 'USD', 'ZAR')),
    CONSTRAINT fuel_entries_volume_unit_ck CHECK (volume_unit IS NULL OR volume_unit IN ('l', 'gal_us', 'gal_imp')),
    CONSTRAINT fuel_entries_distance_unit_ck CHECK (distance_unit IS NULL OR distance_unit IN ('km', 'mi')),
    CONSTRAINT fuel_entries_price_currency_pair_ck CHECK ((unit_price IS NULL AND currency IS NULL) OR (unit_price IS NOT NULL AND currency IS NOT NULL)),
    CONSTRAINT fuel_entries_vehicle_input_ck CHECK ((vehicle_mode = 'none' AND distance_input IS NULL AND distance_unit IS NULL) OR
           (vehicle_mode = 'odometer' AND distance_input IS NOT NULL AND distance_input > 0 AND distance_unit IN ('km', 'mi'))),
    CONSTRAINT fuel_entries_fill_status_ck CHECK ((fill_status IN ('full', 'partial') AND volume IS NOT NULL AND volume > 0 AND distance_input IS NOT NULL AND distance_input > 0) OR
           (fill_status = 'missed' AND volume IS NULL AND unit_price IS NULL AND currency IS NULL))
);

ALTER TABLE fuel_entries ADD CONSTRAINT fuel_entries_vehicle_owner_fk
    FOREIGN KEY (vehicle_id, user_id) REFERENCES vehicles (id, user_id) ON DELETE RESTRICT;

CREATE INDEX fuel_entries_vehicle_cursor_idx ON fuel_entries (vehicle_id, occurred_at DESC, id DESC);
CREATE INDEX fuel_entries_user_cursor_idx ON fuel_entries (user_id, occurred_at DESC, id DESC);

-- +goose Down
DROP TABLE fuel_entries;
DROP TABLE vehicles;
