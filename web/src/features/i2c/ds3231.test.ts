import { expect, it } from 'vitest'
import { decode, readOps, setOps } from './ds3231'

// 19 registers: time 00-06, alarms 07-0D, control 0E, status 0F, aging 10, temperature 11-12.
const regs = (time: string, status: string, temp: string) => `${time}${'00'.repeat(7)}1C${status}00${temp}`

it('reads all registers in one transfer', () => {
  expect(readOps(0x68)).toEqual({ a: 0x68, ops: [{ w: '00' }, { r: 19 }] })
})

it('writes the time in BCD, then clears the oscillator-stopped flag', () => {
  // Sunday 2026-11-22 14:30:08 is weekday 7.
  expect(setOps(0x68, new Date(2026, 10, 22, 14, 30, 8))).toEqual({ a: 0x68, ops: [{ w: '0008301407221126' }, { w: '0F08' }] })
  expect(setOps(0x68, new Date(2026, 10, 23, 9, 5, 0)).ops[0].w).toBe('0000050901231126')
})

it('decodes time, temperature and the stopped flag', () => {
  const rtc = decode(regs('08301407221126', '08', '1E80'))
  expect(rtc).toEqual({ time: new Date(2026, 10, 22, 14, 30, 8), stopped: false, celsius: 30.5 })
  expect(decode(regs('08030001010100', '88', 'FFC0'))).toEqual({ time: new Date(2000, 0, 1, 0, 3, 8), stopped: true, celsius: -0.25 })
})

it('decodes 12-hour mode', () => {
  expect(decode(regs('00007107221126', '08', '1900')).time.getHours()).toBe(23) // 0x71: 12-hour, PM, 11
  expect(decode(regs('00005207221126', '08', '1900')).time.getHours()).toBe(0) // 0x52: 12-hour, AM, 12
})
