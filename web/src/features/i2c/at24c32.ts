import { showBytes } from './chips'

export const SIZE = 0x1000
export const PAGE = 32
export const MAX_READ = 128
export const PER_COMMAND = 512

export const hex4 = (n: number) => n.toString(16).toUpperCase().padStart(4, '0')

export const readOps = (addr: number, at: number, n: number) => ({ a: addr, ops: [{ w: hex4(at) }, { r: n }] })

export const PARTS = SIZE / PER_COMMAND

export const readAllOps = (addr: number) =>
  Array.from({ length: PARTS }, (_, i) => ({
    a: addr,
    ops: Array.from({ length: PER_COMMAND / MAX_READ }, (_, j) => [{ w: hex4(i * PER_COMMAND + j * MAX_READ) }, { r: MAX_READ }]).flat(),
  }))

export function writeOps(addr: number, at: number, data: string): { a: number; ops: { w: string }[] } | string {
  const n = data.length / 2
  if (n === 0) return 'Nothing to write.'
  if (at + n > SIZE) return `The EEPROM ends at ${hex4(SIZE - 1)}.`
  const end = (Math.floor(at / PAGE) + 1) * PAGE
  if (at + n > end) return `A write stays within one 32-byte page: at most ${end - at} bytes from ${hex4(at)}.`
  return { a: addr, ops: [{ w: hex4(at) + data }] }
}

export const textHex = (s: string) => [...new TextEncoder().encode(s)].map((b) => b.toString(16).toUpperCase().padStart(2, '0')).join('')

export const dump = (at: number, r: string): string[] =>
  (r.match(/.{1,32}/g) ?? []).map((row, i) => `${hex4(at + i * 16)}  ${showBytes(row)}`)
