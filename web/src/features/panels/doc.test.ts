import { expect, it } from 'vitest'
import type { PanelWidget } from '@/api/panels'
import { firstFree, newId, sourceOf } from './doc'

const w = (id: string, x: number, y: number, ww: number, h: number): PanelWidget =>
  ({ id, type: 'text', title: '', layout: { x, y, w: ww, h }, targets: [] })

it('finds the first free place, row by row', () => {
  expect(firstFree([], 3, 2)).toEqual({ x: 0, y: 0 })
  expect(firstFree([w('a', 0, 0, 6, 2)], 3, 2)).toEqual({ x: 6, y: 0 })
  expect(firstFree([w('a', 0, 0, 12, 2)], 3, 2)).toEqual({ x: 0, y: 2 })
})

it('a widget wider than the grid still finds a place', () => {
  expect(firstFree([], 20, 2)).toEqual({ x: 0, y: 0 })
  expect(firstFree([w('a', 0, 0, 12, 2)], 20, 2)).toEqual({ x: 0, y: 2 })
})

it('names sources and makes fresh ids', () => {
  expect(sourceOf({ device: 'd', pin: 0 })).toBe('pin')
  expect(sourceOf({ device: 'd', telemetry: 't' })).toBe('telemetry')
  expect(sourceOf({ device: 'd' })).toBeUndefined()
  expect(newId([w('w1', 0, 0, 1, 1), w('w2', 0, 0, 1, 1)])).toBe('w3')
})
