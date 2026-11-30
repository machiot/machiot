-- +goose Up
-- Loops ship compiled into firmware: no blob; run/stop replaces the mode;
-- firmware_id is the image last deployed from this graph (NULL: edited since); pins are the
-- graph's pin nodes, for the I2C bus check.
ALTER TABLE loops ADD COLUMN desired_run boolean NOT NULL DEFAULT true;
UPDATE loops SET desired_run = (desired_mode = 'loop');
ALTER TABLE loops ADD COLUMN firmware_id text REFERENCES firmware (id) ON DELETE SET NULL;
ALTER TABLE loops ADD COLUMN source_id text NOT NULL DEFAULT '';
ALTER TABLE loops ADD COLUMN pins int[] NOT NULL DEFAULT '{}';
ALTER TABLE loops ADD COLUMN reported_state text NOT NULL DEFAULT ''
    CHECK (reported_state IN ('', 'run', 'stop', 'fault', 'legacy'));
ALTER TABLE loops ADD COLUMN reported_r text NOT NULL DEFAULT '';
-- Every stored loop came from the VM: a device reports legacy until it is redeployed.
UPDATE loops SET reported_state = 'legacy' WHERE reported_id <> '';
ALTER TABLE loops DROP COLUMN desired_mode, DROP COLUMN blob, DROP COLUMN blob_id,
    DROP COLUMN reported_mode, DROP COLUMN reported_st, DROP COLUMN reported_err;

-- +goose Down
-- Pre-v1: the blobs are gone, so a down migration drops the loops instead of inventing them.
DELETE FROM loops;
ALTER TABLE loops ADD COLUMN blob bytea NOT NULL, ADD COLUMN blob_id text NOT NULL,
    ADD COLUMN desired_mode text NOT NULL DEFAULT 'direct' CHECK (desired_mode IN ('direct', 'loop')),
    ADD COLUMN reported_mode text NOT NULL DEFAULT '', ADD COLUMN reported_st text NOT NULL DEFAULT '',
    ADD COLUMN reported_err jsonb;
ALTER TABLE loops DROP COLUMN reported_r, DROP COLUMN reported_state, DROP COLUMN pins,
    DROP COLUMN source_id, DROP COLUMN firmware_id, DROP COLUMN desired_run;
