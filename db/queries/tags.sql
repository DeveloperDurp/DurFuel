-- name: UpsertTag :one
INSERT INTO tags (id, user_id, name)
VALUES ($1, $2, $3)
ON CONFLICT (user_id, lower(name)) DO UPDATE SET name = tags.name
RETURNING id, user_id, name, created_at, row_version;

-- name: ListUserTags :many
SELECT id, user_id, name, created_at, row_version
FROM tags
WHERE user_id = $1
ORDER BY lower(name) ASC, id ASC;

-- name: ListVehicleTags :many
SELECT t.id, t.user_id, t.name, t.created_at, t.row_version
FROM tags AS t
WHERE t.user_id = $1
  AND EXISTS (
    SELECT 1
    FROM fuel_entry_tags AS fet
    JOIN fuel_entries AS fe ON fe.id = fet.fuel_entry_id
    WHERE fet.tag_id = t.id
      AND fe.user_id = $1
      AND fe.vehicle_id = $2
  )
ORDER BY lower(t.name) ASC, t.id ASC;

-- name: AttachEntryTag :execrows
INSERT INTO fuel_entry_tags (fuel_entry_id, tag_id)
SELECT fe.id, t.id
FROM fuel_entries AS fe
JOIN tags AS t ON t.id = $3 AND t.user_id = $1
WHERE fe.id = $2 AND fe.user_id = $1
ON CONFLICT (fuel_entry_id, tag_id) DO NOTHING;

-- name: DetachEntryTags :execrows
DELETE FROM fuel_entry_tags AS fet
USING fuel_entries AS fe
WHERE fet.fuel_entry_id = fe.id
  AND fe.id = $2
  AND fe.user_id = $1;

-- name: ListTagsByEntryIDs :many
SELECT fet.fuel_entry_id, t.id, t.user_id, t.name, t.created_at, t.row_version
FROM fuel_entry_tags AS fet
JOIN fuel_entries AS fe ON fe.id = fet.fuel_entry_id AND fe.user_id = $1
JOIN tags AS t ON t.id = fet.tag_id AND t.user_id = $1
WHERE fet.fuel_entry_id = ANY($2::uuid[])
ORDER BY lower(t.name) ASC, t.id ASC;
