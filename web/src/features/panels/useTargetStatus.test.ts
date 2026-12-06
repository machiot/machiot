import { expect, it } from 'vitest'
import { statusOf, summary, worst } from './useTargetStatus'

it('ranks failed > unusable > offline > pending > live', () => {
  expect(statusOf({ online: true })).toEqual({ state: 'live' })
  expect(statusOf({ online: true, pending: true }).state).toBe('pending')
  expect(statusOf({ online: false, pending: true })).toEqual({ state: 'offline', reason: 'queued' })
  expect(statusOf({ online: false }).state).toBe('offline')
  expect(statusOf({ online: true, unusable: 'pin 4 is an input' })).toEqual({ state: 'unusable', reason: 'pin 4 is an input' })
  expect(statusOf({ gone: true }).state).toBe('unusable')
  expect(statusOf({ online: false, failed: 'rejected: busy', unusable: 'x' })).toEqual({ state: 'failed', reason: 'rejected: busy' })
  expect(worst(['live', 'pending', 'offline'])).toBe('offline')
  expect(worst([])).toBe('live')
})

it('writes partial states', () => {
  expect(summary([{ state: 'live' }, { state: 'pending' }, { state: 'live' }])).toBe('2 of 3 confirmed')
  expect(summary([{ state: 'live' }, { state: 'offline' }])).toBe('1 device offline')
  expect(summary([{ state: 'live' }, { state: 'live' }])).toBe('')
})
