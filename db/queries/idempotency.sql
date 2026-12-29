-- name: ClaimIdempotency :one
INSERT INTO idempotency_responses (id,user_id,operation,idempotency_key,request_hash,expires_at)
VALUES ($1,$2,$3,$4,$5,$6)
ON CONFLICT (user_id, operation, idempotency_key) DO UPDATE SET idempotency_key=EXCLUDED.idempotency_key
RETURNING id,user_id,operation,idempotency_key,request_hash,status_code,response_body,response_headers,in_flight,created_at,expires_at,(xmax = 0) AS claimed;
-- name: CompleteIdempotency :execrows
UPDATE idempotency_responses SET status_code=$4,response_body=$5,response_headers=$6,in_flight=false WHERE user_id=$1 AND operation=$2 AND idempotency_key=$3 AND in_flight=true AND expires_at > now();
-- name: DeleteExpiredIdempotency :exec
DELETE FROM idempotency_responses WHERE expires_at <= $1;
