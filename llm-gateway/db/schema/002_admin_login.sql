-- Admins sign in with an ID and a password. API keys only call models.
ALTER TABLE users ADD COLUMN IF NOT EXISTS password_hash text; -- bcrypt; NULL cannot sign in

CREATE TABLE IF NOT EXISTS admin_sessions (
    token_hash bytea PRIMARY KEY CHECK (octet_length(token_hash) = 32),
    user_id    text NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL
);

CREATE INDEX IF NOT EXISTS admin_sessions_user_id ON admin_sessions (user_id);

ALTER TABLE api_keys DROP COLUMN IF EXISTS scope;
