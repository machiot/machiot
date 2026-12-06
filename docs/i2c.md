# I²C

A board with the `i2c` capability (ESP32 DevKit, ESP8266 NodeMCU) runs one I²C bus. From the dashboard's **I2C** tab you turn the bus on, scan it, send raw transfers, and write text to an SSD1306 OLED. The tab has cards for SSD1306 and HD44780 displays, the ADS1115 ADC, the DS3231 clock and the AT24C32 EEPROM; other chips are reachable through the raw console.

The wire format is in [the protocol](protocol.md) (`desired.i2c`, `i2c.scan`, `i2c.xfer`, the `nack` and `bus_error` reasons). The REST routes are in [the API reference](server/api.md) (`## I²C bus`, `## I²C devices`).

## Wiring

| Board | SDA | SCL | Speeds |
|---|---|---|---|
| ESP32 DevKit (`esp32-devkit`) | GPIO21 | GPIO22 | 100 kHz, 400 kHz |
| ESP8266 NodeMCU (`esp8266-nodemcu`) | D2 / GPIO4 | D1 / GPIO5 | 100 kHz, 400 kHz |

- Power the chips from **3.3 V**, never 5 V: the board's pins are not 5 V tolerant.
- SDA and SCL each need a **pull-up to 3.3 V**. Most breakout modules (SSD1306, BME280) carry 4.7 kΩ or 10 kΩ pull-ups. With no module pull-ups, add 4.7 kΩ to each line. With several modules the pull-ups add up in parallel; past about three modules, remove some.
- Keep wires short (under 30 cm). Use 100 kHz on long wires or when a scan finds nothing at 400 kHz.
- Connect the grounds.

While the bus is on, SDA and SCL belong to it. The Pins tab shows them as "I2C bus", and a pin command on either answers 422 `device_mismatch`. Turning the bus off frees both pins.

## Using the I2C tab

1. **Bus.** Choose the pin pair and the speed, then **Enable**. The card shows "pending" until the device reports the same bus. If the device refused it (`invalid`, `bus_error`), the card shows the reason. **Disable** turns it off.
2. **Scan.** **Scan** probes 0x08–0x77 and lists each address that answered, with the chips that usually sit there (0x3C SSD1306, 0x76 BME280/BMP280, and so on). "No device answered: check wiring, power and pull-ups." means nothing acknowledged: check the list above. An address a driver fits gets **Attach as SSD1306**.
3. **Console.** One `i2c.xfer` per **Send**: an address in hex (`3C`), bytes to write in hex (spaces allowed), and a count to read (0–128). The history shows what was sent and the reply as hex and ASCII, or the reason it failed (`nack`: no chip at that address; `bus_error`: anything else). Examples: to an SSD1306 at `3C`, write `00AE` turns the display off and `00AF` on. To a BME280 at `76`, write `D0` and read 1 gives its chip ID, `60`.
4. **Displays.** Each attached SSD1306 gets a card with 8 lines of up to 21 characters and a 128×64 preview drawn in the display's own font. **Show** sends the lines, **Clear display** blanks it, **Detach** removes the card (the chip stays on the bus). The first text after the device connects also initialises the display. A character outside printable ASCII shows as `?`.
5. **Clock and EEPROM.** A DS3231 at 0x68 (**Attach as DS3231**; an MPU6050 answers there too) gets a card that reads the time, the temperature and the oscillator-stopped flag, and shows the drift against this browser. **Set to this browser's time** writes the local time and clears the flag. The chip keeps no time zone. An AT24C32 at 0x50–0x57, the EEPROM on most DS3231 modules, gets a card that reads up to 128 bytes from a memory address as hex and ASCII, or the whole 4 KB with **Read all 4 KB** (eight transfers of 512 bytes, the per-command limit, sent one at a time 100 ms apart with a progress bar; each 128-byte read sets its own address, and a failure says which op NACKed), and writes text or hex there. One write stays within a 32-byte page: the chip wraps at the page end and NACKs while it writes.

6. **ADC.** Each attached ADS1115 gets a card with four tiles, A0–A3 in volts against GND. **Read** reads all four once at the chosen **Range** (full scale ±6.144 V to ±0.256 V; the default ±4.096 V takes a 3.3 V signal without clipping). The bar under each tile is the value against that range. To read continuously, see [Streaming an ADS1115](#streaming-an-ads1115).

Viewers see the tab. Changing the bus, scanning, sending, writing to displays and streaming need the operator role.

## Streaming an ADS1115

The board can read an ADS1115 on its own timer and send the values to telemetry, so the Health tab, the live feed and Grafana show them.

1. On the ADC card, pick an **Interval** (100 ms, 250 ms, 500 ms, 1 s, 5 s, 10 s or 60 s; the default is 1 s) and a **Range**, then turn on **Stream**. Both are saved with the stream.
2. While the chip streams, the card header shows `streaming · 1 s`, the tiles follow the live values, and **Read** is off. **Open in Charts** opens the Charts tab (when Grafana is on, see [telemetry charts](telemetry-charts.md)).
3. Changing the Interval or Range while streaming saves it at once. Turn **Stream** off to stop.

What the server stores: `ads1115.0x48.a0` … `ads1115.0x48.a3` (0x48 is the chip's address), in volts, each at its own millisecond time. The board sends its samples in batches about once a second, so the tiles move in steps of about a second even at 100 ms.

- A board runs at most 4 streams and 10 samples a second in all: one chip at 100 ms, or four at 400 ms. Past that the card says so (`job_limit`) and nothing changes.
- Only the ADS1115 streams. The bus must be on (`bus_off` otherwise). Turning the bus off, or detaching the chip, stops its stream.
- Samples taken while the board is offline are lost, not queued.
- A failed read (`nack`, `bus_error`) raises one `i2c_read` alert on the Health tab, which stays open until someone acknowledges it. Check the wiring and the address.
- A range change can mis-scale up to about 1 s of samples the board had already taken.
- Stream changes are in the audit log as `i2c_stream_set`.

## Using I2C in a loop

A [loop](loop.md) can read, write, and display values on I2C chips on the device itself, with no server in the middle: four
nodes in the **I2C** group of the palette.

- **I2C read** (`I2C_RD`) reads `reg` of the chip at `addr` every `every_ms` (100 ms by default) and outputs
  the last good value. `format` says how to read the bytes: `u8`, `s8`, or 16 bits big-endian (`u16be`,
  `s16be`) or little-endian (`u16le`, `s16le`).
- **I2C read ok** (`I2C_OK`) is on while the last read of the I2C read wired into it succeeded. A failed read
  keeps the last value, so wire this into an `AND` to stop acting on a stale one.
- **I2C write** (`I2C_WR`) writes its input to `reg` as `u8`, `u16be` or `u16le`, clamped to 0..255 or
  0..65535. It writes on the first scan and then whenever the value changes. A failed write is retried until
  it goes through.
- **I2C display** (`I2C_DISP`) shows its numeric input (with an optional up to 16-character `prefix`) on an
  HD44780 LCD (PCF8574 backpack, `0x27`) or SSD1306 OLED (`0x3C`). The display packet sequence is generated
  into that loop's compiled source (`loop_gen.cpp`) and sent as raw I2C writes; `IotCore` itself ships no
  display firmware.
  - SSD1306: only the 128x64 panel. A 128x32 one shows stretched text and no lines 4–7.
  - HD44780: nodes on the same LCD must set the same `backlight`. A prefix cannot use `\` or `~`: the LCD
    shows them as ¥ and →.
  - A display starts 50 ms after the loop, with 5 ms between its set-up steps. Several display nodes take
    turns drawing. A display that misses a packet (unplugged, powered off) is set up again from scratch as soon as
    it answers. A display that was off while its value did not change is not noticed until the next change.
  - A display packet takes up to ~3.3 ms at 100 kHz, so a scan that sends one does one read and no writes
    besides, and display packets and pending writes take turns.

Type the address and register in hex: `48` is 0x48, `27` is 0x27, `3C` is 0x3C. `mode` `raw` is for chips without registers, such as the
PCF8574. It sends no register byte, and `reg` must be 0.

1. Turn the bus on in the I2C tab. A loop with I2C nodes cannot be saved while it is off.
2. Build the loop, or start from the **Relay on an ADS1115 reading** or **Counter on an I2C display** example.
3. Save and deploy. The bus cannot be turned off while the saved loop uses it. Save and deploy a loop without
   I2C nodes first.

- A loop's I2C nodes cannot share the bus pins (SDA, SCL) with pin nodes.
- At most 8 I2C read, write, and display nodes in a loop. The device does at most 4 bus transfers a scan, so many reads
  at short intervals take turns.
- A write goes out at the start of the next scan, one scan after the value changes.
- The device starts the bus by itself (first SDA/SCL pair, 100 kHz) when a loop with I2C nodes starts offline.
  The I2C tab's setting takes over when it connects.
- The loop's I2C nodes show no live values. Wire an `EMIT_TELEM` to a reading to watch it.
- Do not stream the same chip from the ADC card while a loop sets it up: the stream writes its own config.

## Limits

- One write or read op moves at most 128 bytes (`max_xfer`, the Arduino `Wire` buffer) and one command carries at most 16 ops.
- `i2c.*` commands expire after 10 s.
- Streams: 4 per board, 10 samples a second in all, 100 ms to 60 s per stream (see [Streaming an ADS1115](#streaming-an-ads1115)).
- A full SSD1306 frame is 1024 bytes. The ESP32 takes it in one command. The ESP8266's smaller envelope (2048) takes two, so a text there is two commands.
- Loops: 8 I2C nodes, 4 bus transfers a scan (see [Using I2C in a loop](#using-i2c-in-a-loop)).

## Adding a chip driver

A driver lives on the server; the firmware only moves bytes. Use `server/internal/i2c/ssd1306` as the model.

1. Add a package `server/internal/i2c/<chip>` that turns what the user asks for into `i2c.xfer` args (`{"a": <addr>, "ops": [...]}` of `msg.I2COp`), within the board's `max_xfer` and `max_envelope`. Golden tests on the bytes it builds.
2. Allow the driver name: a migration that widens the `driver` CHECK on `device_i2c_devices`, and the driver check behind `pins.ErrAttachInvalid`.
3. Add its route next to the text route in `server/internal/api/i2c_devices.go`, the OpenAPI operation, and a section in `docs/server/api.md`.
4. In the dashboard, map its addresses in `driverAt` (`web/src/features/i2c/chips.ts`) and add a card next to `DisplayCard.tsx`.
5. If the chip needs a font or table on both sides, generate the web copy from Go and check it in a test, as `TestWebFont` does for `font.ts`.
6. To let it stream, implement `i2c.Streamer` (`Job`: the ops of one sample, within the job limits in [the protocol](protocol.md); `Decode`: the reads to named values), register it in `pins.Streamers`, and add golden tests on both, as `server/internal/i2c/ads1115` does. The firmware needs no change.
