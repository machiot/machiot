-- +goose Up
-- Devices attached to a device's I²C bus. inited is true once
-- the display acked its power-on sequence; the gateway clears it on hello.
CREATE TABLE device_i2c_devices (
    org_id     text NOT NULL REFERENCES orgs (id),
    device_id  text NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
    addr       integer NOT NULL CHECK (addr BETWEEN 8 AND 119),
    driver     text NOT NULL CHECK (driver IN ('ssd1306')),
    inited     boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (org_id, device_id, addr)
);

ALTER TABLE device_i2c_devices ENABLE ROW LEVEL SECURITY;
ALTER TABLE device_i2c_devices FORCE ROW LEVEL SECURITY;
CREATE POLICY org_isolation ON device_i2c_devices
    USING (org_id = current_setting('app.org_id', true))
    WITH CHECK (org_id = current_setting('app.org_id', true));
-- As 00011 does for every tenant table: the owner reaches rows only inside store.System.
CREATE POLICY system_access ON device_i2c_devices TO CURRENT_USER
    USING (current_setting('app.system', true) = 'on')
    WITH CHECK (current_setting('app.system', true) = 'on');
GRANT SELECT, INSERT, UPDATE, DELETE ON device_i2c_devices TO iotd_rls;

-- +goose Down
DROP TABLE device_i2c_devices;
