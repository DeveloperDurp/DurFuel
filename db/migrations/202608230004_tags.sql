-- +goose Up
CREATE TABLE tags (
    id uuid PRIMARY KEY,
    user_id uuid NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    name text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    row_version bigint NOT NULL DEFAULT 1 CHECK (row_version > 0)
);

CREATE UNIQUE INDEX tags_user_name_uq ON tags (user_id, lower(name));
CREATE INDEX tags_user_name_idx ON tags (user_id, lower(name), id);

CREATE TABLE fuel_entry_tags (
    fuel_entry_id uuid NOT NULL REFERENCES fuel_entries(id) ON DELETE RESTRICT,
    tag_id uuid NOT NULL REFERENCES tags(id) ON DELETE RESTRICT,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (fuel_entry_id, tag_id)
);

-- +goose Down
DROP TABLE fuel_entry_tags;
DROP TABLE tags;
