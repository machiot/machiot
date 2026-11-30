-- +goose Up
-- One build-and-flash of a device. loop_cpp and source_id are set for a loop
-- deploy. build_id is fwbuild's; firmware_id and rollout_id are ota's once they exist.
CREATE TABLE deploys (
    id          text PRIMARY KEY, -- ULID
    org_id      text NOT NULL REFERENCES orgs (id),
    device_id   text NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
    recipe      jsonb NOT NULL,
    loop_cpp    text,
    source_id   text NOT NULL DEFAULT '', -- %08x of the generated source, as hello.loop.id
    version     text NOT NULL,
    stage       text NOT NULL DEFAULT 'queued'
                CHECK (stage IN ('queued', 'building', 'signing', 'flashing', 'verifying', 'done', 'failed')),
    build_id    text NOT NULL DEFAULT '',
    firmware_id text NOT NULL DEFAULT '',
    rollout_id  text NOT NULL DEFAULT '',
    log_tail    text NOT NULL DEFAULT '',
    error       text NOT NULL DEFAULT '',
    created_by  text NOT NULL DEFAULT '',
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now()
);
-- At most one deploy in progress per device.
CREATE UNIQUE INDEX deploys_active ON deploys (device_id) WHERE stage NOT IN ('done', 'failed');
CREATE INDEX deploys_device ON deploys (device_id, created_at DESC);

ALTER TABLE deploys ENABLE ROW LEVEL SECURITY;
ALTER TABLE deploys FORCE ROW LEVEL SECURITY;
CREATE POLICY org_isolation ON deploys
    USING (org_id = current_setting('app.org_id', true))
    WITH CHECK (org_id = current_setting('app.org_id', true));
CREATE POLICY system_access ON deploys TO CURRENT_USER
    USING (current_setting('app.system', true) = 'on')
    WITH CHECK (current_setting('app.system', true) = 'on');
GRANT SELECT, INSERT, UPDATE, DELETE ON deploys TO iotd_rls;

-- +goose Down
DROP TABLE deploys;
