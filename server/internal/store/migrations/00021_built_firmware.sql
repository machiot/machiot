-- +goose Up
-- An image machiotd built and signed with its build key keeps its recipe; recipe_hash is the
-- version's +<hash>. Both NULL for an uploaded release image.
ALTER TABLE firmware ADD COLUMN recipe jsonb;
ALTER TABLE firmware ADD COLUMN recipe_hash text;

-- +goose Down
ALTER TABLE firmware DROP COLUMN recipe_hash;
ALTER TABLE firmware DROP COLUMN recipe;
