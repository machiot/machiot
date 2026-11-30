import { expect, it } from 'vitest'
import { config, intervals, periodLabel, readOps, streamKeys, volts, WAIT } from './ads1115'

it('starts a single-shot conversion of each channel against GND', () => {
  expect(config(0, 1)).toBe('01C3E3') // OS, AIN0/GND, ±4.096 V, single-shot; 860 SPS, comparator off
  expect(config(3, 0)).toBe('01F1E3')
  expect(config(1, 5)).toBe('01DBE3')
})

it('reads all four channels in sixteen ops within the 512-byte read limit', () => {
  const { a, ops } = readOps(0x48, 1)
  expect(a).toBe(0x48)
  expect(ops).toHaveLength(16)
  expect(ops.slice(0, 4)).toEqual([{ w: '01C3E3' }, { w: '00' }, { r: WAIT }, { r: 2 }])
  expect(ops.reduce((n, o) => n + ('r' in o ? (o.r ?? 0) : 0), 0)).toBe(512)
})

it('turns each value read into volts, signed', () => {
  const r = ['00', '4000', '00', '7FFF', '00', 'FFFF', '00', '8000']
  expect(volts(r, 1)).toEqual([2.048, (0x7fff * 4.096) / 0x8000, -4.096 / 0x8000, -4.096])
})

it('names the stream periods and a streaming chip telemetry keys', () => {
  expect(intervals.map(periodLabel)).toEqual(['100 ms', '250 ms', '500 ms', '1 s', '5 s', '10 s', '60 s'])
  expect(streamKeys(0x48)).toEqual(['ads1115.0x48.a0', 'ads1115.0x48.a1', 'ads1115.0x48.a2', 'ads1115.0x48.a3'])
  expect(streamKeys(0x4b)[3]).toBe('ads1115.0x4B.a3') // the server writes the address as 0x%02X
})
