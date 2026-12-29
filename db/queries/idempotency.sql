-- name: ClaimIdempotency :one
INSERT INTO idempotency_responses AS current (id,user_id,operation,idempotency_key,request_hash,created_at,expires_at)
VALUES ($1,$2,$3,$4,$5,$6,$7)
ON CONFLICT (user_id, operation, idempotency_key) DO UPDATE SET
    id = CASE WHEN current.expires_at <= EXCLUDED.created_at THEN EXCLUDED.id ELSE current.id END,
    request_hash = CASE WHEN current.expires_at <= EXCLUDED.created_at THEN EXCLUDED.request_hash ELSE current.request_hash END,
    created_at = CASE WHEN current.expires_at <= EXCLUDED.created_at THEN EXCLUDED.created_at ELSE current.created_at END,
    expires_at = CASE WHEN current.expires_at <= EXCLUDED.created_at THEN EXCLUDED.expires_at ELSE current.expires_at END,
    in_flight = CASE WHEN current.expires_at <= EXCLUDED.created_at THEN true ELSE current.in_flight END,
    status_code = CASE WHEN current.expires_at > EXCLUDED.created_at THEN current.status_code END,
    response_body = CASE WHEN current.expires_at <= EXCLUDED.created_at THEN EXCLUDED.response_body ELSE current.response_body END,
    response_headers = CASE WHEN current.expires_at <= EXCLUDED.created_at THEN EXCLUDED.response_headers ELSE current.response_headers END
RETURNING id,request_hash,status_code,response_body,response_headers,in_flight,expires_at;
-- name: CompleteIdempotency :execrows
UPDATE idempotency_responses SET status_code=$4,response_body=$5,response_headers=$6,in_flight=false
WHERE user_id=$1 AND operation=$2 AND idempotency_key=$3 AND in_flight AND expires_at > $7 AND id=$8;
-- name: DeleteExpiredIdempotency :exec
DELETE FROM idempotency_responses WHERE expires_at <= $1;
