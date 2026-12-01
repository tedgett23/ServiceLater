
-- name: DeleteTask :execrows
DELETE FROM tasks WHERE id = $1;

-- What points at a record and stops it being deleted: its tasks, and the incidents and changes linked to it as a
-- problem, as the deleter sees them (the foreign keys catch any they cannot see).
-- name: RecordDependents :one
SELECT (SELECT count(*) FROM tasks c WHERE c.parent_id = sqlc.arg('id')::uuid)::bigint AS tasks,
       (SELECT count(*) FROM incidents i WHERE i.problem_id = sqlc.arg('id')::uuid)::bigint AS incidents,
       (SELECT count(*) FROM changes ch WHERE ch.problem_id = sqlc.arg('id')::uuid)::bigint AS changes;

-- Deleted records, newest first, as the reader may see them (those who may delete the type).
-- name: ListRecordDeletions :many
SELECT d.id, d.task_id, d.type, d.reference, d.title, d.record, d.deleted_at,
       d.deleted_by, coalesce(u.name, '')::text AS deleted_by_name
FROM record_deletions d
LEFT JOIN users u ON u.id = d.deleted_by
WHERE (sqlc.narg('type')::text IS NULL OR d.type = sqlc.narg('type'))
ORDER BY d.deleted_at DESC, d.id DESC
LIMIT sqlc.arg('limit') OFFSET sqlc.arg('offset');
