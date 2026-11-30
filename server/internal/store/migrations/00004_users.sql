-- +goose Up

CREATE TABLE users (
    id            text PRIMARY KEY,
    org_id        text NOT NULL REFERENCES orgs (id),
    email         text NOT NULL,
    password_hash text NOT NULL, -- argon2id PHC string
    role          text NOT NULL CHECK (role IN ('owner', 'admin', 'operator', 'viewer')),
    created_at    timestamptz NOT NULL DEFAULT now()
);
-- Login is by email before the organisation is known, so emails are unique
-- across the server, ignoring case.
CREATE UNIQUE INDEX users_email ON users (lower(email));
CREATE UNIQUE INDEX users_one_owner ON users (org_id) WHERE role = 'owner';
CREATE INDEX users_org ON users (org_id);

CREATE TABLE sessions (
    token_hash bytea PRIMARY KEY, -- SHA-256 of the cookie value
    user_id    text NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    org_id     text NOT NULL REFERENCES orgs (id),
    csrf_token text NOT NULL,
    expires_at timestamptz NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX sessions_user ON sessions (user_id);

ALTER TABLE users ENABLE ROW LEVEL SECURITY;
CREATE POLICY org_isolation ON users
    USING (org_id = current_setting('app.org_id', true))
    WITH CHECK (org_id = current_setting('app.org_id', true));

ALTER TABLE sessions ENABLE ROW LEVEL SECURITY;
CREATE POLICY org_isolation ON sessions
    USING (org_id = current_setting('app.org_id', true))
    WITH CHECK (org_id = current_setting('app.org_id', true));

GRANT SELECT, INSERT, UPDATE, DELETE ON users, sessions TO iotd_rls;

-- +goose Down
DROP TABLE sessions;
DROP TABLE users;
