-- name: CreateAudit :one
INSERT INTO audit_events (id,user_id,action,entity_type,entity_id,occurred_at,request_id,metadata) VALUES ($1,$2,$3,$4,$5,$6,$7,$8) RETURNING id,user_id,action,entity_type,entity_id,occurred_at,request_id,metadata;
