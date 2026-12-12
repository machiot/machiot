import type { Outcome } from '@/api/commands'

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

export const addrHex = (addr: number): string => `0x${addr.toString(16).toUpperCase().padStart(2, '0')}`

export type Display = 'ssd1306' | 'hd44780'
export type Driver = Display | 'ads1115' | 'ds3231' | 'at24c32'

export function driverAt(addr: number): Driver | undefined {
  if (addr === 0x3c || addr === 0x3d) return 'ssd1306'
  if (addr >= 0x20 && addr <= 0x27) return 'hd44780'
  if (addr >= 0x48 && addr <= 0x4b) return 'ads1115'
  if (addr >= 0x50 && addr <= 0x57) return 'at24c32'
  if (addr === 0x68) return 'ds3231'
  return undefined
}

export const driverNames: Record<Driver, string> = { ssd1306: 'SSD1306', hd44780: 'LCD', ads1115: 'ADS1115', ds3231: 'DS3231', at24c32: 'AT24C32' }

export const displays: Record<Display, { name: string; lines: number; chars: number }> = {
  ssd1306: { name: 'SSD1306', lines: 8, chars: 21 },
  hd44780: { name: 'LCD', lines: 4, chars: 20 },
}

export const lcdSizes = { '16×2': { lines: 2, chars: 16 }, '20×4': { lines: 4, chars: 20 } } as const
export type LcdSize = keyof typeof lcdSizes

export function parseAddr(s: string): number | undefined {
  const t = s.trim().replace(/^0x/i, '')
  if (!/^[0-9a-f]{1,2}$/i.test(t)) return undefined
  const a = parseInt(t, 16)
  return a >= 0x08 && a <= 0x77 ? a : undefined
}

export function parseHex(s: string): string | undefined {
  const t = s.replace(/\s+/g, '')
  return /^([0-9a-f]{2})*$/i.test(t) ? t.toUpperCase() : undefined
}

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

export function failure(out: Outcome | undefined): string | undefined {
  if (!out || out.status === 'pending' || out.status === 'ok') return undefined
  const op = (out.result as { op?: number } | undefined)?.op
  return `${out.status}: ${out.reason || 'no reason given'}${op === undefined ? '' : ` at op ${op}`}`
}
