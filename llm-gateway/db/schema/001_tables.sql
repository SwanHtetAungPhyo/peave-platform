CREATE TABLE IF NOT EXISTS users (
    id         text PRIMARY KEY,
    name       text NOT NULL,
    is_admin   boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS teams (
    id                  text PRIMARY KEY,
    name                text NOT NULL,
    requests_per_minute integer NOT NULL DEFAULT 60 CHECK (requests_per_minute > 0),
    allowed_models      text[],            -- NULL allows every model
    created_at          timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS team_user_relation (
    relation_id      text PRIMARY KEY,
    team_id          text NOT NULL REFERENCES teams (id) ON DELETE CASCADE,
    user_id          text NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    position         text NOT NULL,
    is_active_member boolean NOT NULL DEFAULT true,
    created_at       timestamptz NOT NULL DEFAULT now(),
    UNIQUE (team_id, user_id)
);

CREATE INDEX IF NOT EXISTS team_user_relation_user_id ON team_user_relation (user_id);

CREATE TABLE IF NOT EXISTS api_keys (
    id           text PRIMARY KEY,         -- the middle part of the key
    team_id      text NOT NULL REFERENCES teams (id),
    name         text NOT NULL,            -- such as billing-service
    scope        text NOT NULL CHECK (scope IN ('inference', 'admin')),
    secret_hash  bytea NOT NULL CHECK (octet_length(secret_hash) = 32),
    created_at   timestamptz NOT NULL DEFAULT now(),
    expires_at   timestamptz,
    last_used_at timestamptz,              -- update at most once a minute
    revoked_at   timestamptz
);

CREATE INDEX IF NOT EXISTS api_keys_team_id ON api_keys (team_id);
