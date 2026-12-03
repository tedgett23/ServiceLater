-- Two-step sign-in (00016_sign_in). Run as the system only: the table is closed to the app role.

-- name: GetMFA :one
SELECT * FROM user_mfa WHERE user_id = $1;

-- name: StartMFA :exec
-- A new secret being set up: replaces one not confirmed yet, never one in use.
INSERT INTO user_mfa (user_id, key_id, nonce, ciphertext)
VALUES ($1, $2, $3, $4)
ON CONFLICT (user_id) DO UPDATE SET key_id = EXCLUDED.key_id, nonce = EXCLUDED.nonce, ciphertext = EXCLUDED.ciphertext,
    last_step = 0, recovery = '{}', created_at = now()
WHERE user_mfa.enabled_at IS NULL;

-- name: EnableMFA :exec
UPDATE user_mfa SET enabled_at = now(), last_step = sqlc.arg('last_step'), recovery = sqlc.arg('recovery')::text[]
WHERE user_id = sqlc.arg('user_id') AND enabled_at IS NULL;

-- name: UseMFAStep :execrows
-- A code's step, used once: refused when a later or the same step was used already.
UPDATE user_mfa SET last_step = sqlc.arg('step') WHERE user_id = sqlc.arg('user_id') AND last_step < sqlc.arg('step');

-- name: UseRecoveryCode :execrows
UPDATE user_mfa SET recovery = array_remove(recovery, sqlc.arg('hash')::text)
WHERE user_id = sqlc.arg('user_id') AND sqlc.arg('hash')::text = ANY(recovery);

-- name: SetRecoveryCodes :exec
UPDATE user_mfa SET recovery = sqlc.arg('recovery')::text[] WHERE user_id = sqlc.arg('user_id') AND enabled_at IS NOT NULL;

-- name: DeleteMFA :execrows
DELETE FROM user_mfa WHERE user_id = $1;

-- Whether the caller (users:manage) may reset this person's: the M1 rule (themselves, roles:manage, or every
-- permission the person holds). Run as the caller.
-- name: MayManageCredentials :one
SELECT (sqlc.arg('user_id')::uuid = app_current_user_id() OR app_can('roles:manage') OR app_covers_user(sqlc.arg('user_id')::uuid))::bool AS may;
