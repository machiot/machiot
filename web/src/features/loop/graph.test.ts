import { expect, it } from 'vitest'
import type { Graph } from '@/api/loop'
import { doorLamp } from '@/test/mockApi'
import { canConnect, fromGraph, newNode, toGraph, wireEdge, type OpNode } from './graph'

const g: Graph = {
  nodes: [...doorLamp.nodes, { id: 'both', type: 'AND', x: 140, y: 200 }],
  wires: [...doorLamp.wires, { from: 'door', to: 'both', port: 1 }],
}

it('round-trips a graph through the canvas unchanged', () => {
  const { nodes, edges } = fromGraph(g)
  expect(nodes[0]).toMatchObject({ id: 'door', type: 'op', position: { x: 40, y: 80 }, data: { type: 'DIN', label: 'Door' } })
  expect(edges[1]).toMatchObject({ source: 'door', target: 'both', sourceHandle: 'out', targetHandle: 'in1' })
  expect(JSON.stringify(toGraph(nodes, edges))).toBe(JSON.stringify(g))
})

it('rounds positions and drops empty params and labels', () => {
  const [n] = fromGraph({ nodes: [{ id: 'c', type: 'CONST', params: { value: 3 } }], wires: [] }).nodes
  const moved: OpNode = { ...n, position: { x: 10.6, y: -2.2 }, data: { ...n.data, params: { value: 3, a: '', b: undefined } } }
  expect(toGraph([moved], [])).toEqual({ nodes: [{ id: 'c', type: 'CONST', params: { value: 3 }, x: 11, y: -2 }], wires: [] })
})

const at = { x: 0, y: 0 }
const node = (id: string, type: string): OpNode => ({ id, type: 'op', position: at, data: { type, params: {}, label: '' } })
const nodes = ['DIN', 'AIN', 'DOUT', 'PWM', 'REMOTE', 'REMOTE_OK', 'EMIT_EVT'].map((t) => node(t.toLowerCase(), t))
const wire = (source: string, target: string, port = 0) => ({ source, target, sourceHandle: 'out', targetHandle: `in${port}` })

it('refuses a wire whose port types do not fit', () => {
  expect(canConnect(nodes, [], wire('din', 'dout'))).toBe(true) // boolean into boolean
  expect(canConnect(nodes, [], wire('din', 'pwm'))).toBe(true) // boolean into number
  expect(canConnect(nodes, [], wire('ain', 'dout'))).toBe(false) // number into boolean
  expect(canConnect(nodes, [], wire('ain', 'emit_evt'))).toBe(true) // either into an emit
  expect(canConnect(nodes, [], wire('remote', 'remote_ok'))).toBe(true)
  expect(canConnect(nodes, [], wire('ain', 'remote_ok'))).toBe(false) // REMOTE_OK takes a REMOTE node only
})

it('refuses a second wire into an input, a wire to itself and a port the node lacks', () => {
  expect(canConnect(nodes, [wireEdge({ from: 'din', to: 'dout', port: 0 })], wire('din', 'dout'))).toBe(false)
  expect(canConnect(nodes, [], wire('dout', 'dout'))).toBe(false)
  expect(canConnect(nodes, [], wire('din', 'dout', 1))).toBe(false)
  expect(canConnect(nodes, [], wire('nope', 'dout'))).toBe(false)
})

it('names a new node after its type with the first free number', () => {
  expect(newNode('DIN', [node('din1', 'DIN'), node('din3', 'DIN')], { x: 5, y: 6 })).toEqual({
    id: 'din2', type: 'op', position: { x: 5, y: 6 }, data: { type: 'DIN', params: {}, label: '' },
  })
})
