-- Sharing records with groups (00030_record_shares).

-- name: ListTaskShares :many
SELECT s.group_id, g.name AS group_name, s.access, s.created_at
FROM task_shares s JOIN groups g ON g.id = s.group_id
WHERE s.task_id = $1
ORDER BY lower(g.name);

-- name: ShareTask :exec
INSERT INTO task_shares (task_id, group_id, access, created_by)
VALUES (sqlc.arg('task_id'), sqlc.arg('group_id'), sqlc.arg('access'), app_current_user_id())
ON CONFLICT (task_id, group_id) DO UPDATE SET access = EXCLUDED.access;

-- name: UnshareTask :execrows
DELETE FROM task_shares WHERE task_id = $1 AND group_id = $2;

-- The caller's share of a record: work, read or '' (none).
-- name: MyTaskShare :one
SELECT coalesce(app_task_share(sqlc.arg('task_id')::uuid), '')::text AS access;

-- Whether someone may be assigned a record by a work share of it.
-- name: UserWorksTask :one
SELECT coalesce(app_user_task_share(sqlc.arg('user_id')::uuid, sqlc.arg('task_id')::uuid), '') = 'work' AS works;
