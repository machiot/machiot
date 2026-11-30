-- +goose Up

-- Transactions switch to this role in store.InOrg so Row-Level Security
-- applies. The role is cluster-wide, so it may already exist.
-- +goose StatementBegin
DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'iotd_rls') THEN
        CREATE ROLE iotd_rls NOLOGIN;
    END IF;
END
$$;
-- +goose StatementEnd
GRANT iotd_rls TO CURRENT_USER;

CREATE TABLE orgs (
    id         text PRIMARY KEY,
    name       text NOT NULL,
    is_default boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX orgs_one_default ON orgs (is_default) WHERE is_default;

CREATE TABLE devices (
    id               text PRIMARY KEY,
    org_id           text NOT NULL REFERENCES orgs (id),
    name             text NOT NULL,
    board_profile    text NOT NULL,
    fw_version       text NOT NULL DEFAULT '',
    protocol_version integer NOT NULL DEFAULT 0,
    secret_hash      bytea NOT NULL,
    status           text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'revoked')),
    last_seen        timestamptz,
    created_at       timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX devices_org ON devices (org_id);

CREATE TABLE provisioning_tokens (
    token_hash    bytea PRIMARY KEY,
    org_id        text NOT NULL REFERENCES orgs (id),
    board_profile text NOT NULL,
    name          text NOT NULL,
    expires_at    timestamptz NOT NULL,
    used_at       timestamptz,
    device_id     text REFERENCES devices (id),
    created_at    timestamptz NOT NULL DEFAULT now()
);

-- Every tenant table: RLS keyed on app.org_id, set per transaction by store.InOrg.
-- New tables in later migrations need the same three statements.
ALTER TABLE orgs ENABLE ROW LEVEL SECURITY;
CREATE POLICY org_isolation ON orgs
    USING (id = current_setting('app.org_id', true))
    WITH CHECK (id = current_setting('app.org_id', true));

ALTER TABLE devices ENABLE ROW LEVEL SECURITY;
CREATE POLICY org_isolation ON devices
    USING (org_id = current_setting('app.org_id', true))
    WITH CHECK (org_id = current_setting('app.org_id', true));

ALTER TABLE provisioning_tokens ENABLE ROW LEVEL SECURITY;
CREATE POLICY org_isolation ON provisioning_tokens
    USING (org_id = current_setting('app.org_id', true))
    WITH CHECK (org_id = current_setting('app.org_id', true));

GRANT SELECT, INSERT, UPDATE, DELETE ON orgs, devices, provisioning_tokens TO iotd_rls;

-- +goose Down
DROP TABLE provisioning_tokens;
DROP TABLE devices;
DROP TABLE orgs;
