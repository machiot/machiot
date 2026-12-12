-- +goose Up

CREATE TABLE ota_rollouts (
    id          text PRIMARY KEY,
    org_id      text NOT NULL REFERENCES orgs (id),
    firmware_id text NOT NULL REFERENCES firmware (id),
    status      text NOT NULL DEFAULT 'running' CHECK (status IN ('running', 'done', 'cancelled')),
    created_by  text NOT NULL DEFAULT '',
    created_at  timestamptz NOT NULL DEFAULT now(),
    finished_at timestamptz
);
CREATE INDEX ota_rollouts_org ON ota_rollouts (org_id, id);

CREATE TABLE ota_jobs (
    id           text PRIMARY KEY,
    org_id       text NOT NULL REFERENCES orgs (id),
    rollout_id   text NOT NULL REFERENCES ota_rollouts (id) ON DELETE CASCADE,
    device_id    text NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
    firmware_id  text NOT NULL REFERENCES firmware (id),
    status       text NOT NULL DEFAULT 'queued'
                 CHECK (status IN ('queued', 'sent', 'succeeded', 'rolled_back', 'failed', 'cancelled')),
    from_version text NOT NULL DEFAULT '',
    command_id   text NOT NULL DEFAULT '',
    reason       text NOT NULL DEFAULT '',
    started_at   timestamptz,
    finished_at  timestamptz
);
CREATE UNIQUE INDEX ota_jobs_active ON ota_jobs (device_id) WHERE status IN ('queued', 'sent');
CREATE INDEX ota_jobs_rollout ON ota_jobs (rollout_id, status);

ALTER TABLE ota_rollouts ENABLE ROW LEVEL SECURITY;
CREATE POLICY org_isolation ON ota_rollouts
    USING (org_id = current_setting('app.org_id', true))
    WITH CHECK (org_id = current_setting('app.org_id', true));
GRANT SELECT, INSERT, UPDATE, DELETE ON ota_rollouts TO iotd_rls;

ALTER TABLE ota_jobs ENABLE ROW LEVEL SECURITY;
CREATE POLICY org_isolation ON ota_jobs
    USING (org_id = current_setting('app.org_id', true))
    WITH CHECK (org_id = current_setting('app.org_id', true));
GRANT SELECT, INSERT, UPDATE, DELETE ON ota_jobs TO iotd_rls;

-- +goose Down
DROP TABLE ota_jobs;
DROP TABLE ota_rollouts;
