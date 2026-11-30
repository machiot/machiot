-- +goose Up

-- Retry bookkeeping for commands (docs/protocol.md §6.2): the server resends
-- a pending command, with the same id, on a back-off schedule until it is
-- acked or its exp passes.
ALTER TABLE commands
    ADD COLUMN attempts integer NOT NULL DEFAULT 0,
    ADD COLUMN sent_at  timestamptz;

-- +goose Down
ALTER TABLE commands
    DROP COLUMN sent_at,
    DROP COLUMN attempts;
