// AT24C32: a 4 KB EEPROM with two-byte addresses, often beside a DS3231.
// A read sets the address, then reads on from it. A write is the address then the data,
// within one 32-byte page: past the page end the chip wraps to the page start. The chip
// then spends up to 10 ms writing and NACKs meanwhile, so one transfer writes one page.

import { showBytes } from './chips'

export const SIZE = 0x1000
export const PAGE = 32
export const MAX_READ = 128 // max_xfer on both boards
export const PER_COMMAND = 512 // read bytes per i2c.xfer, the protocol's limit

export const hex4 = (n: number) => n.toString(16).toUpperCase().padStart(4, '0')

/** readOps reads n bytes from memory address at. */
export const readOps = (addr: number, at: number, n: number) => ({ a: addr, ops: [{ w: hex4(at) }, { r: n }] })

export const PARTS = SIZE / PER_COMMAND

/**
 * readAllOps is the PARTS transfers that read the whole chip, 512 bytes each. Every 128-byte read
 * sets its own address first rather than trusting the chip's counter to carry on after a STOP.
 */
export const readAllOps = (addr: number) =>
  Array.from({ length: PARTS }, (_, i) => ({
    a: addr,
    ops: Array.from({ length: PER_COMMAND / MAX_READ }, (_, j) => [{ w: hex4(i * PER_COMMAND + j * MAX_READ) }, { r: MAX_READ }]).flat(),
  }))

/** writeOps writes data (hex) at memory address at, or says why it cannot. */
export function writeOps(addr: number, at: number, data: string): { a: number; ops: { w: string }[] } | string {
  const n = data.length / 2
  if (n === 0) return 'Nothing to write.'
  if (at + n > SIZE) return `The EEPROM ends at ${hex4(SIZE - 1)}.`
  const end = (Math.floor(at / PAGE) + 1) * PAGE
  if (at + n > end) return `A write stays within one 32-byte page: at most ${end - at} bytes from ${hex4(at)}.`
  return { a: addr, ops: [{ w: hex4(at) + data }] }
}

/** textHex is text as UTF-8 bytes in hex. */
export const textHex = (s: string) => [...new TextEncoder().encode(s)].map((b) => b.toString(16).toUpperCase().padStart(2, '0')).join('')

/** dump is the bytes read at memory address at, 16 to a row, each row its address then hex and ASCII. */
export const dump = (at: number, r: string): string[] =>
  (r.match(/.{1,32}/g) ?? []).map((row, i) => `${hex4(at + i * 16)}  ${showBytes(row)}`)
