-- +goose Up

ALTER TABLE devices ADD COLUMN online boolean NOT NULL DEFAULT false;

CREATE TABLE pins (
    org_id         text NOT NULL REFERENCES orgs (id),
    device_id      text NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
    pin            integer NOT NULL,
    mode           text,
    desired_value  integer,
    failsafe_value integer,
    reported_mode  text,
    reported_value integer,
    updated_at     timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (device_id, pin)
);

CREATE TABLE commands (
    id         text PRIMARY KEY,
    org_id     text NOT NULL REFERENCES orgs (id),
    device_id  text NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
    name       text NOT NULL,
    args       jsonb NOT NULL,
    status     text NOT NULL DEFAULT 'pending'
               CHECK (status IN ('pending', 'ok', 'rejected', 'expired', 'error')),
    reason     text NOT NULL DEFAULT '',
    result     jsonb,
    exp        timestamptz NOT NULL,
    created_by text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    acked_at   timestamptz
);
CREATE INDEX commands_pending ON commands (device_id, exp) WHERE status = 'pending';
CREATE INDEX commands_org ON commands (org_id, created_at);

ALTER TABLE pins ENABLE ROW LEVEL SECURITY;
CREATE POLICY org_isolation ON pins
    USING (org_id = current_setting('app.org_id', true))
    WITH CHECK (org_id = current_setting('app.org_id', true));

ALTER TABLE commands ENABLE ROW LEVEL SECURITY;
CREATE POLICY org_isolation ON commands
    USING (org_id = current_setting('app.org_id', true))
    WITH CHECK (org_id = current_setting('app.org_id', true));

GRANT SELECT, INSERT, UPDATE, DELETE ON pins, commands TO iotd_rls;

-- +goose Down
DROP TABLE commands;
DROP TABLE pins;
ALTER TABLE devices DROP COLUMN online;
