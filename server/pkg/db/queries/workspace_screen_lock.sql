-- name: GetWorkspaceScreenLock :one
SELECT * FROM workspace_screen_lock WHERE workspace_id = $1;

-- name: CreateWorkspaceScreenLock :one
-- Fence workspace teardown, and never replace another owner's concurrent setup.
INSERT INTO workspace_screen_lock (workspace_id, password_hash, idle_timeout_minutes, lock_on_switch)
SELECT w.id, sqlc.arg(password_hash)::text, sqlc.arg(idle_timeout_minutes)::integer, sqlc.arg(lock_on_switch)::boolean
FROM workspace w WHERE w.id = sqlc.arg(workspace_id) FOR KEY SHARE
ON CONFLICT DO NOTHING
RETURNING version;

-- name: RotateWorkspaceScreenLock :one
UPDATE workspace_screen_lock SET version = gen_random_uuid(), password_hash = $3,
    idle_timeout_minutes = $4, lock_on_switch = $5, recovery_hash = '', recovery_sent_at = NULL
WHERE workspace_id = $1 AND version = $2
RETURNING version;

-- name: SendWorkspaceScreenLockRecovery :execrows
UPDATE workspace_screen_lock SET recovery_hash = $3, recovery_sent_at = now()
WHERE workspace_id = $1 AND version = $2
  AND (recovery_sent_at IS NULL OR recovery_sent_at <= now() - interval '1 minute');

-- name: DeleteWorkspaceScreenLock :execrows
DELETE FROM workspace_screen_lock WHERE workspace_id = $1 AND version = $2
  AND (sqlc.arg(by_password)::boolean OR
       (recovery_hash = sqlc.arg(expected_hash) AND recovery_sent_at > now() - interval '10 minutes'));
