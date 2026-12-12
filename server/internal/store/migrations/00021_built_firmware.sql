-- +goose Up
ALTER TABLE firmware ADD COLUMN recipe jsonb;
ALTER TABLE firmware ADD COLUMN recipe_hash text;

-- +goose Down
ALTER TABLE firmware DROP COLUMN recipe_hash;
ALTER TABLE firmware DROP COLUMN recipe;
