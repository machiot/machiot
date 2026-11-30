import { expect, test } from 'vitest'
import { ago, bytes, dateTime, duration, metric, version } from './format'

test('ago reads relative to now and falls back to the date after a week', () => {
  const now = Date.parse('2026-11-22T12:00:00Z')
  expect(ago('2026-11-22T11:59:40Z', now)).toBe('just now')
  expect(ago('2026-11-22T11:55:00Z', now)).toBe('5 minutes ago')
  expect(ago('2026-11-22T09:00:00Z', now)).toBe('3 hours ago')
  expect(ago('2026-11-21T12:00:00Z', now)).toBe('yesterday')
  expect(ago('2026-11-25T12:00:00Z', now)).toBe('in 3 days')
  expect(ago('2026-10-01T12:00:00Z', now)).not.toMatch(/ago/)
})

test('duration picks the largest sensible unit', () => {
  expect(duration(0.85)).toBe('850 µs')
  expect(duration(450)).toBe('450 ms')
  expect(duration(30000)).toBe('30 s')
  expect(duration(300000)).toBe('5 min')
  expect(duration(7500000)).toBe('2 h 5 min')
  expect(duration(3600000)).toBe('1 h')
  expect(duration(273600000)).toBe('3 d 4 h')
})

test('bytes uses kB and MB', () => {
  expect(bytes(512)).toBe('512 B')
  expect(bytes(31840)).toBe('31.8 kB')
  expect(bytes(1234567)).toBe('1.2 MB')
})

test('metric names known keys and pins', () => {
  expect(metric('sys.mem.free').format(31840)).toBe('31.8 kB')
  expect(metric('pin.23')).toMatchObject({ label: 'Pin 23' })
  expect(metric('pin.23').format(1)).toBe('high')
  expect(metric('adc.34').label).toBe('Pin 34 (ADC)')
  expect(metric('sim.temp')).toMatchObject({ label: 'sim.temp' })
})

test('version turns a dev stamp into a date', () => {
  expect(version('1.2.0')).toBe('1.2.0')
  expect(version('0.0.0-dev.20261122122739')).toBe(`dev build, ${dateTime(Date.UTC(2026, 10, 22, 12, 27, 39))}`)
})
