-- +goose Up

-- Signed firmware images. The bytes live on disk under
-- ota.storage_dir; this row is the metadata.
CREATE TABLE firmware (
    id         text PRIMARY KEY, -- ULID
    org_id     text NOT NULL REFERENCES orgs (id),
    board      text NOT NULL, -- board profile ID
    version    text NOT NULL,
    sha256     text NOT NULL, -- hex
    signature  bytea NOT NULL, -- ECDSA P-256, ASN.1 DER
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
