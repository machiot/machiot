/** A header pin as printed on the board; p is the GPIO, absent for power, ground and the like. */
export type HeaderPin = { name: string; p?: number }
/** A board's top view, antenna up and USB down: both headers listed top to bottom. */
export type Layout = { id: string; name: string; left: HeaderPin[]; right: HeaderPin[] }

const g = (name: string, p: number): HeaderPin => ({ name, p })
const n = (name: string): HeaderPin => ({ name })

// ESP32 DevKitC V4 (Espressif docs, J2 and J3).
const esp32_38: Layout = {
  id: '38',
  name: '38 pins (DevKitC)',
  left: [n('3V3'), n('EN'), g('VP', 36), g('VN', 39), g('34', 34), g('35', 35), g('32', 32), g('33', 33), g('25', 25), g('26', 26), g('27', 27), g('14', 14), g('12', 12), n('GND'), g('13', 13), g('D2', 9), g('D3', 10), g('CMD', 11), n('5V')],
  right: [n('GND'), g('23', 23), g('22', 22), g('TX', 1), g('RX', 3), g('21', 21), n('GND'), g('19', 19), g('18', 18), g('5', 5), g('17', 17), g('16', 16), g('4', 4), g('0', 0), g('2', 2), g('15', 15), g('D1', 8), g('D0', 7), g('CLK', 6)],
}

// DOIT ESP32 DevKit V1, the common 30-pin clone.
const esp32_30: Layout = {
  id: '30',
  name: '30 pins (DevKit V1)',
  left: [n('EN'), g('VP', 36), g('VN', 39), g('D34', 34), g('D35', 35), g('D32', 32), g('D33', 33), g('D25', 25), g('D26', 26), g('D27', 27), g('D14', 14), g('D12', 12), g('D13', 13), n('GND'), n('VIN')],
  right: [g('D23', 23), g('D22', 22), g('TX0', 1), g('RX0', 3), g('D21', 21), g('D19', 19), g('D18', 18), g('D5', 5), g('TX2', 17), g('RX2', 16), g('D4', 4), g('D2', 2), g('D15', 15), n('GND'), n('3V3')],
}

// NodeMCU v3 (Amica/LoLin, 30 pins). A0 is pin 17 in the profile.
const nodemcu: Layout = {
  id: 'nodemcu',
  name: 'NodeMCU',
  left: [g('A0', 17), n('RSV'), n('RSV'), g('SD3', 10), g('SD2', 9), g('SD1', 8), g('CMD', 11), g('SD0', 7), g('CLK', 6), n('GND'), n('3V3'), n('EN'), n('RST'), n('GND'), n('VIN')],
  right: [g('D0', 16), g('D1', 5), g('D2', 4), g('D3', 0), g('D4', 2), n('3V3'), n('GND'), g('D5', 14), g('D6', 12), g('D7', 13), g('D8', 15), g('RX', 3), g('TX', 1), n('GND'), n('3V3')],
}

/** layouts lists each board's header variants by profile id; the first is the default. */
export const layouts: Record<string, Layout[]> = {
  'esp32-devkit': [esp32_38, esp32_30],
  'esp8266-nodemcu': [nodemcu],
}
