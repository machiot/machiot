-- +goose Up
-- I²C streams: an attached chip can stream (a read job the board runs on a
-- timer), and a failed read raises an i2c_read alert. "range" is quoted
-- because it is an SQL keyword.
ALTER TABLE device_i2c_devices
    ADD COLUMN stream_ms integer CHECK (stream_ms BETWEEN 100 AND 60000),
    ADD COLUMN "range" smallint NOT NULL DEFAULT 1 CHECK ("range" BETWEEN 0 AND 5);
ALTER TABLE alerts DROP CONSTRAINT alerts_kind_check;
ALTER TABLE alerts ADD CONSTRAINT alerts_kind_check
    CHECK (kind IN ('task_overrun', 'low_memory', 'watchdog', 'assertion', 'loop_fault', 'loop_invalid', 'i2c_read'));

-- +goose Down
DELETE FROM alerts WHERE kind = 'i2c_read';
ALTER TABLE alerts DROP CONSTRAINT alerts_kind_check;
ALTER TABLE alerts ADD CONSTRAINT alerts_kind_check
    CHECK (kind IN ('task_overrun', 'low_memory', 'watchdog', 'assertion', 'loop_fault', 'loop_invalid'));
ALTER TABLE device_i2c_devices DROP COLUMN stream_ms, DROP COLUMN "range";
