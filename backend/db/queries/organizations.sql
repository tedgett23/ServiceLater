-- Organizations (00002_people): customers. Read under RLS (the provider's people see all, others their own).

-- name: ListOrganizations :many
SELECT o.*,
       (SELECT count(*) FROM users u WHERE u.organization_id = o.id AND u.deactivated_at IS NULL)::bigint AS people,
       (SELECT count(*) FROM groups g WHERE g.organization_id = o.id)::bigint AS groups
FROM organizations o
WHERE sqlc.narg('q')::text IS NULL OR o.name ILIKE '%' || sqlc.narg('q') || '%' ESCAPE '\'
ORDER BY lower(o.name)
LIMIT sqlc.arg('lim');

-- name: GetOrganization :one
SELECT * FROM organizations WHERE id = $1;

-- name: GetOrganizationByName :one
SELECT * FROM organizations WHERE lower(name) = lower(sqlc.arg('name')::text);

-- name: CreateOrganization :one
INSERT INTO organizations (name, fields) VALUES ($1, $2) RETURNING *;

-- name: UpdateOrganization :one
UPDATE organizations SET name = $2, fields = $3 WHERE id = $1 RETURNING *;

-- name: DeleteOrganization :execrows
DELETE FROM organizations WHERE id = $1;

-- name: OrganizationsByID :many
SELECT id, name FROM organizations WHERE id = ANY(sqlc.arg('ids')::uuid[]);

-- A new record's organization: its requester's (null for the provider's people).
-- name: RequesterOrganization :one
SELECT o.id, o.name FROM users u LEFT JOIN organizations o ON o.id = u.organization_id WHERE u.id = $1;

-- name: SetUserOrganization :exec
UPDATE users SET organization_id = sqlc.narg('organization_id') WHERE id = sqlc.arg('id');

-- name: SetGroupOrganization :exec
UPDATE groups SET organization_id = sqlc.narg('organization_id') WHERE id = sqlc.arg('id');

-- name: ListOrganizationPeople :many
SELECT id, name, email, role, deactivated_at FROM users
WHERE organization_id = $1 AND app_name IS NULL
ORDER BY lower(name), id
LIMIT 500;

-- name: ListOrganizationGroups :many
SELECT id, name FROM groups WHERE organization_id = $1 ORDER BY lower(name);
