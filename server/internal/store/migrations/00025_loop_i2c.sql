-- +goose Up
ALTER TABLE loops ADD COLUMN i2c boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE loops DROP COLUMN i2c;
