-- +goose Up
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
CREATE POLICY system_access ON device_i2c TO CURRENT_USER
    USING (current_setting('app.system', true) = 'on')
    WITH CHECK (current_setting('app.system', true) = 'on');
GRANT SELECT, INSERT, UPDATE, DELETE ON device_i2c TO iotd_rls;

-- +goose Down
DROP TABLE device_i2c;
