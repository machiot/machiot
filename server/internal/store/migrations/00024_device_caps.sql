-- +goose Up
-- hello.caps: the board's caps masked by the compiled features.
-- NULL until the first hello; commands then fall back to the profile's caps.
ALTER TABLE devices ADD COLUMN caps text[];

-- +goose Down
ALTER TABLE devices DROP COLUMN caps;
