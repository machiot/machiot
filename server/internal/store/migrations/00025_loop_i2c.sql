-- +goose Up
-- True when the saved loop has an I2C_RD or I2C_WR node: the bus may not be turned off under it.
ALTER TABLE loops ADD COLUMN i2c boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE loops DROP COLUMN i2c;
