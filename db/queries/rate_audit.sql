-- name: UpsertRateLimit :one
INSERT INTO auth_rate_limit_windows (id,subject_key,window_started_at,request_count,blocked_until) VALUES ($1,$2,$3,1,$4) ON CONFLICT (subject_key,window_started_at) DO UPDATE SET request_count=auth_rate_limit_windows.request_count+1, blocked_until=EXCLUDED.blocked_until RETURNING id,subject_key,window_started_at,request_count,blocked_until;
-- name: CreateAudit :one
INSERT INTO audit_events (id,user_id,action,entity_type,entity_id,occurred_at,request_id,metadata) VALUES ($1,$2,$3,$4,$5,$6,$7,$8) RETURNING id,user_id,action,entity_type,entity_id,occurred_at,request_id,metadata;
-- name: ListAudits :many
SELECT id,user_id,action,entity_type,entity_id,occurred_at,request_id,metadata FROM audit_events WHERE user_id=$1 AND ($2::timestamptz = '0001-01-01 00:00:00+00'::timestamptz OR occurred_at < $2 OR (occurred_at = $2 AND id < $3::uuid)) ORDER BY occurred_at DESC,id DESC LIMIT $4;
