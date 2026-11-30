-- +goose Up

-- Security event log (docs/security.md). IDs are ULIDs, so they sort by time.
-- actor_id is the user who acted ('' for the CLI or a device); subject_id is
-- what was acted on (a device or token ID). Never a secret or an email.
CREATE TABLE security_events (
    id         text PRIMARY KEY,
    org_id     text NOT NULL REFERENCES orgs (id),
    kind       text NOT NULL,
    actor_id   text NOT NULL DEFAULT '',
    subject_id text NOT NULL DEFAULT '',
    ip         text NOT NULL DEFAULT '',
    detail     text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX security_events_org ON security_events (org_id, id DESC);

ALTER TABLE security_events ENABLE ROW LEVEL SECURITY;
CREATE POLICY org_isolation ON security_events
    USING (org_id = current_setting('app.org_id', true))
    WITH CHECK (org_id = current_setting('app.org_id', true));
-- Append-only: no UPDATE or DELETE for the tenant role.
GRANT SELECT, INSERT ON security_events TO iotd_rls;

-- +goose Down
DROP TABLE security_events;
