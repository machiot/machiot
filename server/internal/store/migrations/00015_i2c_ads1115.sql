-- +goose Up
-- An ADS1115 4-channel ADC as a third I²C driver; the dashboard builds its reads.
ALTER TABLE device_i2c_devices DROP CONSTRAINT device_i2c_devices_driver_check;
ALTER TABLE device_i2c_devices ADD CONSTRAINT device_i2c_devices_driver_check CHECK (driver IN ('ssd1306', 'hd44780', 'ads1115'));

-- +goose Down
DELETE FROM device_i2c_devices WHERE driver = 'ads1115';
ALTER TABLE device_i2c_devices DROP CONSTRAINT device_i2c_devices_driver_check;
ALTER TABLE device_i2c_devices ADD CONSTRAINT device_i2c_devices_driver_check CHECK (driver IN ('ssd1306', 'hd44780'));
