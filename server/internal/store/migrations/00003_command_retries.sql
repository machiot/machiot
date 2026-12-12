-- +goose Up

ALTER TABLE commands
    ADD COLUMN attempts integer NOT NULL DEFAULT 0,
    ADD COLUMN sent_at  timestamptz;

-- +goose Down
ALTER TABLE commands
    DROP COLUMN sent_at,
    DROP COLUMN attempts;
