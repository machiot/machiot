-- +goose Up
ALTER TABLE devices ADD COLUMN caps text[];

-- +goose Down
ALTER TABLE devices DROP COLUMN caps;
