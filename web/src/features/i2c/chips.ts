import type { Outcome } from '@/api/commands'

// Likely chips per address; each row covers lo..hi.
const table: [lo: number, hi: number, chip: string][] = [
  [0x20, 0x27, 'PCF8574/MCP23017'],
  [0x23, 0x23, 'BH1750'],
  [0x38, 0x38, 'AHT20'],
  [0x3c, 0x3d, 'SSD1306'],
  [0x40, 0x40, 'INA219/PCA9685'],
  [0x44, 0x45, 'SHT3x'],
  [0x48, 0x4b, 'ADS1115'],
  [0x50, 0x57, 'AT24C32 EEPROM'],
  [0x5c, 0x5c, 'BH1750'],
  [0x68, 0x68, 'MPU6050/DS3231'],
  [0x76, 0x77, 'BME280/BMP280'],
]

export const chipsAt = (addr: number): string[] => table.filter(([lo, hi]) => addr >= lo && addr <= hi).map(([, , chip]) => chip)

/** addrHex is an address as the tab shows it: 0x3C. */
export const addrHex = (addr: number): string => `0x${addr.toString(16).toUpperCase().padStart(2, '0')}`

export type Display = 'ssd1306' | 'hd44780'
export type Driver = Display | 'ads1115' | 'ds3231' | 'at24c32'

/** driverAt is the server driver that fits addr: an SSD1306 OLED, a character LCD on a PCF8574 backpack, an ADS1115 ADC, a DS3231 clock or an AT24C32 EEPROM. */
export function driverAt(addr: number): Driver | undefined {
  if (addr === 0x3c || addr === 0x3d) return 'ssd1306'
  if (addr >= 0x20 && addr <= 0x27) return 'hd44780'
  if (addr >= 0x48 && addr <= 0x4b) return 'ads1115'
  if (addr >= 0x50 && addr <= 0x57) return 'at24c32'
  if (addr === 0x68) return 'ds3231' // an MPU6050 answers here too
  return undefined
}

/** driverNames is how the dashboard names each driver. */
export const driverNames: Record<Driver, string> = { ssd1306: 'SSD1306', hd44780: 'LCD', ads1115: 'ADS1115', ds3231: 'DS3231', at24c32: 'AT24C32' }

/** displays is each display driver's name and text size. */
export const displays: Record<Display, { name: string; lines: number; chars: number }> = {
  ssd1306: { name: 'SSD1306', lines: 8, chars: 21 },
  hd44780: { name: 'LCD', lines: 4, chars: 20 },
}

/** lcdSizes are the HD44780 glass sizes; the chip cannot report which one it drives, so the viewer picks. */
export const lcdSizes = { '16×2': { lines: 2, chars: 16 }, '20×4': { lines: 4, chars: 20 } } as const
export type LcdSize = keyof typeof lcdSizes

/** parseAddr reads a 7-bit address in hex ("3C" or "0x3C"); undefined outside 0x08-0x77. */
export function parseAddr(s: string): number | undefined {
  const t = s.trim().replace(/^0x/i, '')
  if (!/^[0-9a-f]{1,2}$/i.test(t)) return undefined
  const a = parseInt(t, 16)
  return a >= 0x08 && a <= 0x77 ? a : undefined
}

/** parseHex strips whitespace: upper-case hex, '' for none, undefined when it is not whole bytes of hex. */
export function parseHex(s: string): string | undefined {
  const t = s.replace(/\s+/g, '')
  return /^([0-9a-f]{2})*$/i.test(t) ? t.toUpperCase() : undefined
}

/** showBytes is the bytes as spaced hex, then as printable ASCII with '.' for the rest. */
export function showBytes(hex: string): string {
  const bytes = hex.match(/../g) ?? []
  const ascii = bytes
    .map((b) => {
      const c = parseInt(b, 16)
      return c >= 0x20 && c <= 0x7e ? String.fromCharCode(c) : '.'
    })
    .join('')
  return `${bytes.join(' ')} |${ascii}|`
}

/** failure is why a transfer failed, or undefined while pending or ok. */
export function failure(out: Outcome | undefined): string | undefined {
  if (!out || out.status === 'pending' || out.status === 'ok') return undefined
  const op = (out.result as { op?: number } | undefined)?.op
  return `${out.status}: ${out.reason || 'no reason given'}${op === undefined ? '' : ` at op ${op}`}`
}
