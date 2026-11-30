// ADS1115: a 4-channel 16-bit ADC. One i2c.xfer reads A0-A3 against GND,
// four ops per channel, sixteen in all (the protocol's limit):
//   write config (start a single-shot conversion at 860 SPS, comparator off)
//   point at the conversion register
//   read WAIT throwaway bytes: i2c.xfer has no delay op, so the read is the wait
//   read the 2-byte result
// A conversion takes at most 1.3 ms; WAIT bytes take about 2.9 ms at 400 kHz
// and 11 ms at 100 kHz. 4 × (WAIT + 2) is exactly the 512-byte read limit.

import { addrHex } from './chips'

export const WAIT = 126
export const CHANNELS = 4

/** ranges are the gain settings' full scale in volts, by PGA code. Inputs never go past VDD + 0.3 V whatever the range. */
export const ranges = [6.144, 4.096, 2.048, 1.024, 0.512, 0.256] as const

const hex = (b: number) => b.toString(16).toUpperCase().padStart(2, '0')

/** config is the config-register write that starts one conversion of channel ch at PGA code pga. */
export function config(ch: number, pga: number): string {
  const hi = 0x80 | ((4 + ch) << 4) | (pga << 1) | 0x01 // OS start, MUX AINch vs GND, PGA, single-shot
  return `01${hex(hi)}E3` // 860 SPS, comparator disabled
}

/** readOps is the i2c.xfer args that read every channel at PGA code pga. */
export function readOps(addr: number, pga: number) {
  const ops = Array.from({ length: CHANNELS }, (_, ch) => [{ w: config(ch, pga) }, { w: '00' }, { r: WAIT }, { r: 2 }]).flat()
  return { a: addr, ops }
}

/** volts decodes an ok result's reads (wait, value per channel) into each channel's volts at PGA code pga. */
export function volts(r: string[], pga: number): number[] {
  return Array.from({ length: CHANNELS }, (_, ch) => {
    const raw = parseInt(r[ch * 2 + 1] ?? '', 16)
    const signed = raw >= 0x8000 ? raw - 0x10000 : raw
    return (signed * ranges[pga]) / 0x8000
  })
}

/** intervals are the stream periods the card offers, in ms (the server takes any 100-60000). */
export const intervals = [100, 250, 500, 1000, 5000, 10000, 60000]

/** periodLabel names a stream period: 100 ms, 1 s. */
export const periodLabel = (ms: number) => (ms < 1000 ? `${ms} ms` : `${ms / 1000} s`)

/** streamKeys are the telemetry keys the server stores a streaming chip's A0-A3 under, in volts. */
export const streamKeys = (addr: number) =>
  Array.from({ length: CHANNELS }, (_, ch) => `ads1115.${addrHex(addr)}.a${ch}`)

/** jobLimit explains a 422 job_limit: every stream on a board shares the board's job limits. */
export const jobLimit =
  'This board runs at most 4 streams and 10 samples a second in all (one ADC at 100 ms, or four at 400 ms). Slow down or stop another stream first.'
