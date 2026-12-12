-- +goose Up
ALTER TABLE loops ADD COLUMN tune jsonb NOT NULL DEFAULT '[]';

-- +goose Down
ALTER TABLE loops DROP COLUMN tune;
