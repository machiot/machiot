-- +goose Up

-- Alerts raised from task-manager stats (docs/firmware/task-manager.md).
CREATE TABLE alerts (
    id         text PRIMARY KEY, -- ULID: sorts by creation time
    org_id     text NOT NULL REFERENCES orgs (id),
    device_id  text NOT NULL REFERENCES devices (id) ON DELETE CASCADE,
    kind       text NOT NULL CHECK (kind IN ('task_overrun', 'low_memory', 'watchdog', 'assertion')),
    subject    text NOT NULL DEFAULT '', -- the task name for task_overrun
    value      double precision NOT NULL,
    message    text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    acked_at   timestamptz,
    acked_by   text NOT NULL DEFAULT '' -- user ID
);
-- One open alert per device, kind and subject: a condition that persists
-- raises a single alert until someone acknowledges it.
CREATE UNIQUE INDEX alerts_open ON alerts (device_id, kind, subject) WHERE acked_at IS NULL;
CREATE INDEX alerts_org_id ON alerts (org_id, id);

ALTER TABLE alerts ENABLE ROW LEVEL SECURITY;
CREATE POLICY org_isolation ON alerts
    USING (org_id = current_setting('app.org_id', true))
    WITH CHECK (org_id = current_setting('app.org_id', true));
GRANT SELECT, INSERT, UPDATE, DELETE ON alerts TO iotd_rls;

-- +goose Down
DROP TABLE alerts;
