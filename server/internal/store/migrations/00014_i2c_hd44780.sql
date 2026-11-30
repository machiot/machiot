-- +goose Up
-- A character LCD (HD44780 behind a PCF8574 backpack) as a second I²C driver.
ALTER TABLE device_i2c_devices DROP CONSTRAINT device_i2c_devices_driver_check;
ALTER TABLE device_i2c_devices ADD CONSTRAINT device_i2c_devices_driver_check CHECK (driver IN ('ssd1306', 'hd44780'));

-- +goose Down
DELETE FROM device_i2c_devices WHERE driver = 'hd44780';
ALTER TABLE device_i2c_devices DROP CONSTRAINT device_i2c_devices_driver_check;
ALTER TABLE device_i2c_devices ADD CONSTRAINT device_i2c_devices_driver_check CHECK (driver IN ('ssd1306'));
