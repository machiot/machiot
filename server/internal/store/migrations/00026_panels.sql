-- +goose Up
-- A page of widgets that org members build (docs/panels.md). doc is saved whole
-- with a version check; share_* are for public links (Plan B).
CREATE TABLE panels (
    id             text PRIMARY KEY, -- ULID
    org_id         text NOT NULL REFERENCES orgs (id),
    name           text NOT NULL CHECK (length(name) BETWEEN 1 AND 64),
    icon           text NOT NULL DEFAULT '',  -- lucide icon name; '' = default icon
    position       int  NOT NULL DEFAULT 0,   -- sidebar order, ascending
    doc            jsonb NOT NULL,
    version        int  NOT NULL DEFAULT 1,   -- bumped on every save
    share_token    text UNIQUE,               -- NULL = no public link
    share_pw_hash  text NOT NULL DEFAULT '',
    share_display  text NOT NULL DEFAULT 'hidden' CHECK (share_display  IN ('everyone', 'password', 'hidden')),
    share_controls text NOT NULL DEFAULT 'hidden' CHECK (share_controls IN ('everyone', 'password', 'hidden')),
    share_epoch    int  NOT NULL DEFAULT 0,
    updated_by     text NOT NULL DEFAULT '',  -- user:<id> or token:<id>
    updated_at     timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX panels_org ON panels (org_id, position);

ALTER TABLE panels ENABLE ROW LEVEL SECURITY;
ALTER TABLE panels FORCE ROW LEVEL SECURITY;
CREATE POLICY org_isolation ON panels
    USING (org_id = current_setting('app.org_id', true))
    WITH CHECK (org_id = current_setting('app.org_id', true));
CREATE POLICY system_access ON panels TO CURRENT_USER
    USING (current_setting('app.system', true) = 'on')
    WITH CHECK (current_setting('app.system', true) = 'on');
GRANT SELECT, INSERT, UPDATE, DELETE ON panels TO iotd_rls;

-- +goose Down
DROP TABLE panels;
