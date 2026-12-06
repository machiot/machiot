-- +goose Up
-- The tunable node params of the saved loop, [[node, p0, p1], ...]: what loop.tune and hello's
-- desired.loop.tune send to a device running the same build (docs/loop.md, Tuning).
ALTER TABLE loops ADD COLUMN tune jsonb NOT NULL DEFAULT '[]';

-- +goose Down
ALTER TABLE loops DROP COLUMN tune;
