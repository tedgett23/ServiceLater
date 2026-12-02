-- Rows of apps' tables (00027_app_tables), as the reader may see them (data:read:<table>, by row-level security).

-- name: ListRows :many
-- A table's rows by name, optionally those whose name contains q (any case).
SELECT * FROM app_rows
WHERE table_name = sqlc.arg('table_name')
  AND (sqlc.narg('q')::text IS NULL OR display ILIKE '%' || sqlc.narg('q') || '%' ESCAPE '\')
ORDER BY lower(display), id
LIMIT sqlc.arg('lim') OFFSET sqlc.arg('off');

-- name: CountRows :one
SELECT count(*) FROM app_rows
WHERE table_name = sqlc.arg('table_name')
  AND (sqlc.narg('q')::text IS NULL OR display ILIKE '%' || sqlc.narg('q') || '%' ESCAPE '\');

-- name: GetRow :one
SELECT * FROM app_rows WHERE table_name = sqlc.arg('table_name') AND id = sqlc.arg('id');

-- name: GetRowByDisplay :one
-- A row by its name, any case: what an import matches on and find_row() looks up.
SELECT * FROM app_rows WHERE table_name = sqlc.arg('table_name') AND lower(display) = lower(sqlc.arg('display'));

-- name: ListRowsByIDs :many
SELECT * FROM app_rows WHERE id = ANY(sqlc.arg('ids')::uuid[]);

-- name: CreateRow :one
INSERT INTO app_rows (table_name, display, fields, created_by)
VALUES (sqlc.arg('table_name'), sqlc.arg('display'), sqlc.arg('fields'), app_current_user_id())
RETURNING *;

-- name: UpdateRow :one
UPDATE app_rows SET display = sqlc.arg('display'), fields = sqlc.arg('fields')
WHERE table_name = sqlc.arg('table_name') AND id = sqlc.arg('id')
RETURNING *;

-- name: DeleteRow :execrows
DELETE FROM app_rows WHERE table_name = sqlc.arg('table_name') AND id = sqlc.arg('id');

-- name: ListRowHistory :many
SELECT h.id, h.at, h.recorded_at, h.action, h.field, h.old, h.new, coalesce(u.name, '')::text AS actor_name
FROM record_history h LEFT JOIN users u ON u.id = h.actor_id
WHERE h.subject = 'row' AND h.subject_id = sqlc.arg('id')
ORDER BY h.at, h.id;

-- name: ReferenceExists :one
SELECT app_reference_exists(sqlc.arg('target')::text, sqlc.arg('id')::uuid)::bool;

-- name: ReferenceLabels :many
SELECT id::uuid AS id, label::text AS label, key::text AS key FROM app_reference_labels(sqlc.arg('people')::uuid[], sqlc.arg('groups')::uuid[], sqlc.arg('rows')::uuid[]);

-- name: GetPersonFields :one
-- A person's added fields as the reader may see them ({} when none are set, or the reader may not read them).
SELECT coalesce((SELECT fields FROM person_fields WHERE user_id = sqlc.arg('user_id')::uuid), '{}'::jsonb)::jsonb AS fields;

-- name: SetPersonFields :exec
INSERT INTO person_fields (user_id, fields) VALUES (sqlc.arg('user_id')::uuid, sqlc.arg('fields')::jsonb)
ON CONFLICT (user_id) DO UPDATE SET fields = EXCLUDED.fields;

-- name: ListPersonHistory :many
SELECT h.id, h.at, h.action, h.field, h.old, h.new, coalesce(u.name, '')::text AS actor_name
FROM record_history h LEFT JOIN users u ON u.id = h.actor_id
WHERE h.subject = 'person' AND h.subject_id = sqlc.arg('user_id')::uuid
ORDER BY h.at, h.id
LIMIT 500;
