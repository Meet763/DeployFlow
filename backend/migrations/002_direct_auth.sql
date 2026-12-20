ALTER TABLE identity_users ALTER COLUMN status SET DEFAULT 'active';
UPDATE identity_users SET status = 'active' WHERE status = 'pending';
CREATE TABLE IF NOT EXISTS identity_sessions (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id bigint NOT NULL REFERENCES identity_users(id) ON DELETE CASCADE,
    token_hash bytea NOT NULL UNIQUE,
    expires_at timestamptz NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS identity_sessions_active_idx ON identity_sessions (token_hash, expires_at);
