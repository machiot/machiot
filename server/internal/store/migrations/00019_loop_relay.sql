-- +goose Up
ALTER TABLE loops ADD COLUMN emitted jsonb NOT NULL DEFAULT '{}';
ALTER TABLE loops ADD COLUMN reported_err jsonb;

ALTER TABLE alerts DROP CONSTRAINT alerts_kind_check;
ALTER TABLE alerts ADD CONSTRAINT alerts_kind_check
    CHECK (kind IN ('task_overrun', 'low_memory', 'watchdog', 'assertion', 'loop_fault', 'loop_invalid'));

-- +goose Down
DELETE FROM alerts WHERE kind IN ('loop_fault', 'loop_invalid');
ALTER TABLE alerts DROP CONSTRAINT alerts_kind_check;
ALTER TABLE alerts ADD CONSTRAINT alerts_kind_check
    CHECK (kind IN ('task_overrun', 'low_memory', 'watchdog', 'assertion'));
ALTER TABLE loops DROP COLUMN reported_err;
ALTER TABLE loops DROP COLUMN emitted;
