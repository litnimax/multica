CREATE TABLE IF NOT EXISTS workspace_screen_lock (
    workspace_id uuid PRIMARY KEY,
    version uuid NOT NULL DEFAULT gen_random_uuid(),
    password_hash text NOT NULL,
    idle_timeout_minutes integer NOT NULL CHECK (idle_timeout_minutes BETWEEN 0 AND 1440),
    lock_on_switch boolean NOT NULL,
    recovery_hash text NOT NULL DEFAULT '',
    recovery_sent_at timestamptz
);
