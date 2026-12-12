import { addrHex } from './chips'

export const WAIT = 126
export const CHANNELS = 4

export const ranges = [6.144, 4.096, 2.048, 1.024, 0.512, 0.256] as const

const hex = (b: number) => b.toString(16).toUpperCase().padStart(2, '0')

export function config(ch: number, pga: number): string {
  const hi = 0x80 | ((4 + ch) << 4) | (pga << 1) | 0x01
  return `01${hex(hi)}E3`
}

export function readOps(addr: number, pga: number) {
  const ops = Array.from({ length: CHANNELS }, (_, ch) => [{ w: config(ch, pga) }, { w: '00' }, { r: WAIT }, { r: 2 }]).flat()
  return { a: addr, ops }
}

export function volts(r: string[], pga: number): number[] {
  return Array.from({ length: CHANNELS }, (_, ch) => {
    const raw = parseInt(r[ch * 2 + 1] ?? '', 16)
    const signed = raw >= 0x8000 ? raw - 0x10000 : raw
    return (signed * ranges[pga]) / 0x8000
  })
}

export const intervals = [100, 250, 500, 1000, 5000, 10000, 60000]

export const periodLabel = (ms: number) => (ms < 1000 ? `${ms} ms` : `${ms / 1000} s`)

export const streamKeys = (addr: number) =>
  Array.from({ length: CHANNELS }, (_, ch) => `ads1115.${addrHex(addr)}.a${ch}`)

export const jobLimit =
  'This board runs at most 4 streams and 10 samples a second in all (one ADC at 100 ms, or four at 400 ms). Slow down or stop another stream first.'
