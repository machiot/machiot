import { expect, it } from 'vitest'
import type { Graph } from '@/api/loop'
import { doorLamp } from '@/test/mockApi'
import { canConnect, fromGraph, loopFile, newNode, parseLoopFile, toGraph, wireEdge, type OpNode } from './graph'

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
const nodes = ['DIN', 'AIN', 'DOUT', 'PWM', 'REMOTE', 'REMOTE_OK', 'I2C_RD', 'I2C_OK', 'EMIT_EVT'].map((t) => node(t.toLowerCase(), t))
const wire = (source: string, target: string, port = 0) => ({ source, target, sourceHandle: 'out', targetHandle: `in${port}` })

it('refuses a wire whose port types do not fit', () => {
  expect(canConnect(nodes, [], wire('din', 'dout'))).toBe(true) // boolean into boolean
  expect(canConnect(nodes, [], wire('din', 'pwm'))).toBe(true) // boolean into number
  expect(canConnect(nodes, [], wire('ain', 'dout'))).toBe(false) // number into boolean
  expect(canConnect(nodes, [], wire('ain', 'emit_evt'))).toBe(true) // either into an emit
  expect(canConnect(nodes, [], wire('remote', 'remote_ok'))).toBe(true)
  expect(canConnect(nodes, [], wire('i2c_rd', 'i2c_ok'))).toBe(true)
  expect(canConnect(nodes, [], wire('ain', 'i2c_ok'))).toBe(false) // I2C_OK takes an I2C_RD node only
  expect(canConnect(nodes, [], wire('i2c_rd', 'pwm'))).toBe(true) // a reading is a number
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

it('reads a loop file or a bare graph, and refuses a malformed one', () => {
  const parse = (v: unknown) => parseLoopFile(JSON.stringify(v))
  expect(parse(loopFile(g, 'esp32-devkit'))).toEqual({ graph: g, board: 'esp32-devkit' })
  expect(parse(g)).toEqual({ graph: g })
  expect(() => parseLoopFile('nope')).toThrow('not JSON')
  expect(() => parse({ ...loopFile(g, 'b'), format: 'other' })).toThrow('unknown format')
  expect(() => parse({ ...loopFile(g, 'b'), version: 2 })).toThrow('version 2')
  expect(() => parse({ format: 'machiot-loop', version: 1, graph: g })).toThrow('needs a board')
  expect(() => parse({ nodes: [] })).toThrow('nodes and wires')
  expect(() => parse({ nodes: [{ id: 'a' }], wires: [] })).toThrow('id and a type')
  expect(() => parse({ nodes: [{ id: 'a', type: 'DIN' }, { id: 'a', type: 'DIN' }], wires: [] })).toThrow('used twice')
  expect(() => parse({ nodes: [{ id: 'a', type: 'DIN', x: '1' }], wires: [] })).toThrow('malformed')
  expect(() => parse({ nodes: [{ id: 'a', type: 'DIN' }], wires: [{ from: 'a', to: 'b', port: 0 }] })).toThrow('missing node')
  expect(() => parse({ nodes: [{ id: 'a', type: 'NOPE' }], wires: [] })).toThrow('unknown type')
  expect(() => parse({ nodes: [{ id: 'a', type: 'DOUT', params: { pin: { p: 2 } } }], wires: [] })).toThrow('malformed setting')
  expect(() => parse({ nodes: [{ id: 'a', type: 'DIN', params: { pull: 1 } }], wires: [] })).toThrow('malformed setting')
  const two = [{ id: 'a', type: 'DIN' }, { id: 'b', type: 'DOUT' }]
  expect(() => parse({ nodes: two, wires: [{ from: 'a', to: 'b', port: 1 }] })).toThrow('cannot be drawn')
  expect(() => parse({ nodes: two, wires: [{ from: 'b', to: 'b', port: 0 }] })).toThrow('cannot be drawn')
  expect(() => parse({ nodes: two, wires: [{ from: 'a', to: 'b', port: 0 }, { from: 'a', to: 'b', port: 0 }] })).toThrow('cannot be drawn')
})
