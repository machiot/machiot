-- +goose Up
-- A device's I²C bus: the desired setting, with sda, scl and
-- hz all NULL when the bus is off, and the bus the device last reported in
-- state (protocol §3.3), err included. No row: off, nothing reported.
CREATE TABLE device_i2c (
    org_id     text NOT NULL REFERENCES orgs (id),
    device_id  text NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
    sda        integer,
    scl        integer,
    hz         integer,
    reported   jsonb,
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (org_id, device_id),
    CHECK ((sda IS NULL) = (scl IS NULL) AND (sda IS NULL) = (hz IS NULL))
);

ALTER TABLE device_i2c ENABLE ROW LEVEL SECURITY;
ALTER TABLE device_i2c FORCE ROW LEVEL SECURITY;
CREATE POLICY org_isolation ON device_i2c
    USING (org_id = current_setting('app.org_id', true))
    WITH CHECK (org_id = current_setting('app.org_id', true));
-- As 00011 does for every tenant table: the owner reaches rows only inside store.System.
CREATE POLICY system_access ON device_i2c TO CURRENT_USER
    USING (current_setting('app.system', true) = 'on')
    WITH CHECK (current_setting('app.system', true) = 'on');
GRANT SELECT, INSERT, UPDATE, DELETE ON device_i2c TO iotd_rls;

-- +goose Down
DROP TABLE device_i2c;
