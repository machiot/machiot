-- +goose Up

ALTER TABLE users
    ADD COLUMN totp_secret    bytea,                       -- NULL until setup starts; cleared on disable
    ADD COLUMN totp_enabled   boolean NOT NULL DEFAULT false,
    ADD COLUMN totp_last_step bigint  NOT NULL DEFAULT 0;  -- last accepted 30 s step; refuses a reused code

CREATE TABLE api_tokens (
    id           text PRIMARY KEY,                -- ULID; safe to show and log
    org_id       text NOT NULL REFERENCES orgs (id),
    user_id      text NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    name         text NOT NULL CHECK (length(name) BETWEEN 1 AND 100),
    token_hash   bytea NOT NULL UNIQUE,           -- SHA-256 of the full "iot_..." token
    scopes       text[] NOT NULL CHECK (cardinality(scopes) > 0),
    expires_at   timestamptz,                     -- NULL = never
    last_used_at timestamptz,
    created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX api_tokens_user ON api_tokens (user_id);

ALTER TABLE api_tokens ENABLE ROW LEVEL SECURITY;
CREATE POLICY org_isolation ON api_tokens
    USING (org_id = current_setting('app.org_id', true))
    WITH CHECK (org_id = current_setting('app.org_id', true));

GRANT SELECT, INSERT, UPDATE, DELETE ON api_tokens TO iotd_rls;

-- +goose Down
DROP TABLE api_tokens;
ALTER TABLE users DROP COLUMN totp_secret, DROP COLUMN totp_enabled, DROP COLUMN totp_last_step;
