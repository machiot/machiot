-- +goose Up

-- One deployed loop per device. params is the PARAM list in
-- PARAM order, each with its bounds and current value. reported_* is what the
-- device last said in hello.loop.
CREATE TABLE loops (
    device_id     text PRIMARY KEY REFERENCES devices (id) ON DELETE CASCADE,
    org_id        text NOT NULL REFERENCES orgs (id),
    graph         jsonb NOT NULL,
    blob          bytea NOT NULL,
    blob_id       text NOT NULL,
    desired_mode  text NOT NULL DEFAULT 'direct' CHECK (desired_mode IN ('direct', 'loop')),
    params        jsonb NOT NULL DEFAULT '[]',
    slots         jsonb NOT NULL DEFAULT '{}', -- graph id -> slot, resolves emit links
    reported_id   text NOT NULL DEFAULT '',
    reported_mode text NOT NULL DEFAULT '',
    reported_st   text NOT NULL DEFAULT '',
    updated_by    text NOT NULL DEFAULT '', -- user:<id> or token:<id>
    updated_at    timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX loops_org ON loops (org_id);

-- A REMOTE node of dst_device reads src_device's pin or emit node.
-- Rebuilt on every deploy; the loop service checks both are in org_id.
CREATE TABLE loop_links (
    org_id     text NOT NULL REFERENCES orgs (id),
    dst_device text NOT NULL REFERENCES loops (device_id) ON DELETE CASCADE,
    remote_idx int  NOT NULL CHECK (remote_idx >= 0),
    src_device text NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
    src_kind   text NOT NULL CHECK (src_kind IN ('pin', 'emit')),
    src_ref    text NOT NULL, -- the pin number, or the emit node's graph id
    PRIMARY KEY (dst_device, remote_idx)
);
CREATE INDEX loop_links_src ON loop_links (src_device);

ALTER TABLE loops ENABLE ROW LEVEL SECURITY;
ALTER TABLE loops FORCE ROW LEVEL SECURITY;
CREATE POLICY org_isolation ON loops
    USING (org_id = current_setting('app.org_id', true))
    WITH CHECK (org_id = current_setting('app.org_id', true));
CREATE POLICY system_access ON loops TO CURRENT_USER
    USING (current_setting('app.system', true) = 'on')
    WITH CHECK (current_setting('app.system', true) = 'on');
GRANT SELECT, INSERT, UPDATE, DELETE ON loops TO iotd_rls;

ALTER TABLE loop_links ENABLE ROW LEVEL SECURITY;
ALTER TABLE loop_links FORCE ROW LEVEL SECURITY;
CREATE POLICY org_isolation ON loop_links
    USING (org_id = current_setting('app.org_id', true))
    WITH CHECK (org_id = current_setting('app.org_id', true));
CREATE POLICY system_access ON loop_links TO CURRENT_USER
    USING (current_setting('app.system', true) = 'on')
    WITH CHECK (current_setting('app.system', true) = 'on');
GRANT SELECT, INSERT, UPDATE, DELETE ON loop_links TO iotd_rls;

-- +goose Down
DROP TABLE loop_links;
DROP TABLE loops;
