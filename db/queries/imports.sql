-- name: CreateImportBatch :one
INSERT INTO import_batches (id,user_id,filename,status,expires_at) VALUES ($1,$2,$3,$4,$5) RETURNING id,user_id,filename,status,created_at,expires_at,completed_at,row_version;
-- name: GetImportBatch :one
SELECT id,user_id,filename,status,created_at,expires_at,completed_at,row_version FROM import_batches WHERE id=$1 AND user_id=$2;
-- name: AddImportRow :one
INSERT INTO import_rows (id,batch_id,row_number,raw_data,status,error_detail) SELECT $1,$2,$3,$4,$5,$6 WHERE EXISTS (SELECT 1 FROM import_batches WHERE id=$2 AND user_id=$7 AND status='pending') RETURNING id,batch_id,row_number,raw_data,status,error_detail,created_at;
-- name: UpdateImportBatch :execrows
UPDATE import_batches SET status=$3, completed_at=$4, row_version=row_version+1 WHERE id=$1 AND user_id=$2 AND row_version=$5
  AND (status='pending' OR (status='processing' AND $3='completed'));
-- name: DeleteImportRows :exec
DELETE FROM import_rows WHERE batch_id=$1 AND EXISTS (SELECT 1 FROM import_batches WHERE id=$1 AND user_id=$2
  AND status IN ('pending', 'processing') FOR UPDATE);
-- name: DeleteImportBatch :execrows
DELETE FROM import_batches WHERE id=$1 AND user_id=$2 AND status='pending';
