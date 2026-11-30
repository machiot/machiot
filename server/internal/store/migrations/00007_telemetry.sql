-- +goose Up

-- One row per value, partitioned by month on ts. The telemetry
-- service creates and drops the partitions; nothing else does. There is no
-- primary key and no foreign key: TimescaleDB can take a table without them
-- over as a hypertable later, inserts stay cheap, and a deleted device's
-- rows age out with retention.
CREATE TABLE telemetry (
    org_id    text NOT NULL,
    device_id text NOT NULL,
    ts        timestamptz NOT NULL,
    key       text NOT NULL,
    value     double precision NOT NULL
) PARTITION BY RANGE (ts);
CREATE INDEX telemetry_device_key_ts ON telemetry (device_id, key, ts);

-- The distinct keys of each device: the cap telemetry.max_keys_per_device
-- counts these, and the API lists them without scanning telemetry.
CREATE TABLE telemetry_keys (
    org_id     text NOT NULL REFERENCES orgs (id),
    device_id  text NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
    key        text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (device_id, key)
);

-- RLS and grants are on the parents only. A partition has neither, so the
-- tenant role can reach rows only through the parent, where the policy applies.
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
