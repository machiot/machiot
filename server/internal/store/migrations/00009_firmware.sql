-- +goose Up

CREATE TABLE firmware (
    id         text PRIMARY KEY,
    org_id     text NOT NULL REFERENCES orgs (id),
    board      text NOT NULL,
    version    text NOT NULL,
    sha256     text NOT NULL,
    signature  bytea NOT NULL,
    size       bigint NOT NULL CHECK (size > 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (org_id, board, version)
);

ALTER TABLE firmware ENABLE ROW LEVEL SECURITY;
CREATE POLICY org_isolation ON firmware
    USING (org_id = current_setting('app.org_id', true))
    WITH CHECK (org_id = current_setting('app.org_id', true));
GRANT SELECT, INSERT, UPDATE, DELETE ON firmware TO iotd_rls;

-- +goose Down
DROP TABLE firmware;
