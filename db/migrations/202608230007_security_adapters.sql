-- +goose Up
ALTER TABLE personal_access_token_scopes DROP CONSTRAINT IF EXISTS personal_access_token_scopes_scope_check;
ALTER TABLE personal_access_token_scopes ADD CONSTRAINT personal_access_token_scopes_scope_check CHECK (scope IN ('vehicles:read', 'vehicles:write', 'fuel_entries:read', 'fuel_entries:write', 'stats:read', 'exports:read'));
ALTER TABLE idempotency_responses DROP CONSTRAINT IF EXISTS idempotency_responses_user_id_idempotency_key_key;
ALTER TABLE idempotency_responses DROP CONSTRAINT IF EXISTS idempotency_responses_status_code_check;
ALTER TABLE idempotency_responses ADD COLUMN operation text NOT NULL DEFAULT '';
ALTER TABLE idempotency_responses ALTER COLUMN status_code DROP NOT NULL;
ALTER TABLE idempotency_responses ALTER COLUMN response_body DROP DEFAULT;
ALTER TABLE idempotency_responses ALTER COLUMN response_body TYPE bytea USING convert_to(response_body::text, 'UTF8');
ALTER TABLE idempotency_responses ALTER COLUMN response_body SET DEFAULT decode('7b7d', 'hex');
ALTER TABLE idempotency_responses ADD COLUMN response_headers jsonb NOT NULL DEFAULT '{}'::jsonb;
ALTER TABLE idempotency_responses ADD COLUMN in_flight boolean NOT NULL DEFAULT true;
ALTER TABLE idempotency_responses ADD CONSTRAINT idempotency_responses_user_operation_key_key UNIQUE (user_id, operation, idempotency_key);
ALTER TABLE idempotency_responses ADD CONSTRAINT idempotency_responses_status_code_check CHECK (status_code IS NULL OR status_code BETWEEN 100 AND 599);

-- Existing rows were completed responses before in-flight state was introduced.
UPDATE idempotency_responses SET in_flight = false;

-- +goose Down
-- The legacy cache cannot represent pending requests or distinguish operations.
DELETE FROM idempotency_responses WHERE in_flight OR status_code IS NULL;
DELETE FROM idempotency_responses WHERE (user_id, idempotency_key) IN (
    SELECT user_id, idempotency_key FROM idempotency_responses
    GROUP BY user_id, idempotency_key HAVING count(*) > 1
);
ALTER TABLE idempotency_responses DROP CONSTRAINT IF EXISTS idempotency_responses_status_code_check;
ALTER TABLE idempotency_responses DROP CONSTRAINT IF EXISTS idempotency_responses_user_operation_key_key;
ALTER TABLE idempotency_responses DROP COLUMN in_flight;
ALTER TABLE idempotency_responses DROP COLUMN response_headers;
ALTER TABLE idempotency_responses ALTER COLUMN response_body DROP DEFAULT;
ALTER TABLE idempotency_responses ALTER COLUMN response_body TYPE jsonb USING COALESCE(NULLIF(convert_from(response_body, 'UTF8'), ''), '{}')::jsonb;
ALTER TABLE idempotency_responses ALTER COLUMN response_body SET DEFAULT '{}'::jsonb;
ALTER TABLE idempotency_responses ALTER COLUMN status_code SET NOT NULL;
ALTER TABLE idempotency_responses DROP COLUMN operation;
ALTER TABLE idempotency_responses ADD CONSTRAINT idempotency_responses_user_id_idempotency_key_key UNIQUE (user_id, idempotency_key);
ALTER TABLE personal_access_token_scopes DROP CONSTRAINT IF EXISTS personal_access_token_scopes_scope_check;
ALTER TABLE personal_access_token_scopes ADD CONSTRAINT personal_access_token_scopes_scope_check CHECK (scope IN ('fuel:read', 'fuel:write', 'vehicle:read', 'vehicle:write', 'profile:read'));
