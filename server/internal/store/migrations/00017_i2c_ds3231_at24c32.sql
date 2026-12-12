-- +goose Up
ALTER TABLE device_i2c_devices DROP CONSTRAINT device_i2c_devices_driver_check;
ALTER TABLE device_i2c_devices ADD CONSTRAINT device_i2c_devices_driver_check CHECK (driver IN ('ssd1306', 'hd44780', 'ads1115', 'ds3231', 'at24c32'));

-- +goose Down
DELETE FROM device_i2c_devices WHERE driver IN ('ds3231', 'at24c32');
ALTER TABLE device_i2c_devices DROP CONSTRAINT device_i2c_devices_driver_check;
ALTER TABLE device_i2c_devices ADD CONSTRAINT device_i2c_devices_driver_check CHECK (driver IN ('ssd1306', 'hd44780', 'ads1115'));
