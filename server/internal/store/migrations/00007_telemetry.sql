-- +goose Up

CREATE TABLE telemetry (
    org_id    text NOT NULL,
    device_id text NOT NULL,
    ts        timestamptz NOT NULL,
    key       text NOT NULL,
    value     double precision NOT NULL
) PARTITION BY RANGE (ts);
CREATE INDEX telemetry_device_key_ts ON telemetry (device_id, key, ts);

CREATE TABLE telemetry_keys (
    org_id     text NOT NULL REFERENCES orgs (id),
    device_id  text NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
    key        text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (device_id, key)
);

ALTER TABLE telemetry ENABLE ROW LEVEL SECURITY;
CREATE POLICY org_isolation ON telemetry
    USING (org_id = current_setting('app.org_id', true))
    WITH CHECK (org_id = current_setting('app.org_id', true));

ALTER TABLE telemetry_keys ENABLE ROW LEVEL SECURITY;
CREATE POLICY org_isolation ON telemetry_keys
    USING (org_id = current_setting('app.org_id', true))
    WITH CHECK (org_id = current_setting('app.org_id', true));

GRANT SELECT, INSERT, UPDATE, DELETE ON telemetry, telemetry_keys TO iotd_rls;

-- +goose Down
DROP TABLE telemetry_keys;
DROP TABLE telemetry;
