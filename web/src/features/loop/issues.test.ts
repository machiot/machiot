import { expect, it } from 'vitest'
import { ApiError } from '@/api/client'
import { doorLamp, loopOf } from '@/test/mockApi'
import { byNode, compileErrors, missingInputs, nodeName, statusOf } from './issues'

it('finds required inputs with no wire, and skips optional ones', () => {
  expect(missingInputs(doorLamp)).toEqual([])
  expect(missingInputs({ nodes: [{ id: 'and1', type: 'AND' }, ...doorLamp.nodes], wires: [] })).toEqual([
    { node: 'and1', msg: 'input a is not wired' },
    { node: 'and1', msg: 'input b is not wired' },
    { node: 'lamp', msg: 'input in is not wired' },
  ])
})

it('reads the node errors of a 422, and falls back to the message', () => {
  const e = new ApiError(422, 'compile_failed', 'the loop does not compile', {
    errors: [{ node: 'door', reason: 'reserved_pin', msg: 'pin 1 is reserved' }, { node: '', reason: 'too_many', msg: 'too many PARAM nodes' }],
  })
  expect(compileErrors(e)).toEqual([{ node: 'door', msg: 'pin 1 is reserved' }, { msg: 'too many PARAM nodes' }])
  expect(compileErrors(new ApiError(409, 'conflict', 'the device is revoked'))).toEqual([{ msg: 'the device is revoked' }])
  expect(compileErrors(new TypeError('Failed to fetch'))).toEqual([{ msg: 'Failed to fetch' }])
})

it('joins the errors of one node', () => {
  expect(byNode([{ node: 'a', msg: 'x' }, { msg: 'whole graph' }, { node: 'a', msg: 'y' }])).toEqual({ a: 'x; y' })
})

it('picks the status badge from the reported state, then whether the device has this graph', () => {
  const l = loopOf(doorLamp)
  expect(statusOf(null)).toBeUndefined()
  expect(statusOf(l)).toEqual({ text: 'running', tone: 'success' })
  expect(statusOf({ ...l, reported_state: 'stop' })).toEqual({ text: 'stopped', tone: 'secondary' })
  expect(statusOf({ ...l, reported_state: 'fault', reported_r: 'watchdog' })).toEqual({ text: 'faulted: watchdog', tone: 'error' })
  expect(statusOf({ ...l, reported_state: 'fault' })).toEqual({ text: 'faulted', tone: 'error' })
  expect(statusOf({ ...l, reported_state: 'legacy' })).toEqual({ text: 'redeploy needed', tone: 'warning' })
  expect(statusOf({ ...l, firmware_id: null })).toEqual({ text: 'not deployed', tone: 'warning' })
  expect(statusOf({ ...l, reported_id: 'ffffffff' })).toEqual({ text: 'pending deploy', tone: 'warning' })
})

it('names a node by label, else its human kind, adding the id when two share a name', () => {
  const g = { nodes: [...doorLamp.nodes, { id: 'and1', type: 'AND' }, { id: 'and2', type: 'AND' }, { id: 'ton1', type: 'TON' }], wires: [] }
  expect(nodeName(g, 'door')).toBe('Door')
  expect(nodeName(g, 'ton1')).toBe('On delay')
  expect(nodeName(g, 'and2')).toBe('All of (and2)')
  expect(nodeName(g, 'gone')).toBe('gone')
})
