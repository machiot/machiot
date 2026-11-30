import { expect, it } from 'vitest'
import { fmt, polyline } from './LineChart'

it('scales points into the 300×80 box and formats values', () => {
  expect(polyline([{ t: 0, v: 0 }, { t: 10, v: 5 }, { t: 20, v: 10 }], 0, 20, 0, 10)).toBe('0,80 150,40 300,0')
  expect(polyline([{ t: 5, v: 1 }], 0, 20, 0, 3)).toBe('75,53.3')
  expect([fmt(21.5), fmt(410), fmt(1 / 3), fmt(undefined)]).toEqual(['21.5', '410', '0.3', '—'])
})
