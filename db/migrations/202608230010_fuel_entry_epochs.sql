-- +goose Up
ALTER TABLE fuel_entries ADD COLUMN epoch_id uuid;
UPDATE fuel_entries AS entries
SET epoch_id = epochs.id
FROM vehicle_calculation_epochs AS epochs
WHERE epochs.vehicle_id = entries.vehicle_id
  AND epochs.user_id = entries.user_id
  AND epochs.started_at = (
      SELECT max(candidate.started_at)
      FROM vehicle_calculation_epochs AS candidate
      WHERE candidate.vehicle_id = entries.vehicle_id
        AND candidate.user_id = entries.user_id
        AND candidate.started_at <= entries.occurred_at
  );
ALTER TABLE fuel_entries ADD CONSTRAINT fuel_entries_epoch_owner_fk
    FOREIGN KEY (epoch_id, vehicle_id, user_id)
    REFERENCES vehicle_calculation_epochs (id, vehicle_id, user_id)
    ON DELETE RESTRICT;
CREATE INDEX fuel_entries_epoch_idx ON fuel_entries (epoch_id, occurred_at ASC, id ASC);

-- +goose Down
DROP INDEX fuel_entries_epoch_idx;
ALTER TABLE fuel_entries DROP CONSTRAINT fuel_entries_epoch_owner_fk;
ALTER TABLE fuel_entries DROP COLUMN epoch_id;
