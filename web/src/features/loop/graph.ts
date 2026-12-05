import type { Connection, Edge, Node } from '@xyflow/react'
import type { Graph, Wire } from '@/api/loop'
import { opByName, type Params, type PortType } from './ops'

/** OpData is a canvas node's payload; the node id is the graph id. error and live are display only (LoopEditor's props). */
export type OpData = { type: string; params: Params; label: string; error?: string; live?: string }
export type OpNode = Node<OpData, 'op'>

/** portOf reads an input handle id: 'in1' → 1. */
export const portOf = (handle: string | null | undefined): number => Number(handle?.slice(2))

export const wireEdge = (w: Wire): Edge => ({
  id: `${w.from}>${w.to}.${w.port}`, source: w.from, target: w.to, sourceHandle: 'out', targetHandle: `in${w.port}`,
})

export function fromGraph(g: Graph): { nodes: OpNode[]; edges: Edge[] } {
  return {
    nodes: g.nodes.map((n) => ({
      id: n.id, type: 'op', position: { x: n.x ?? 0, y: n.y ?? 0 }, data: { type: n.type, params: n.params ?? {}, label: n.label ?? '' },
    })),
    edges: g.wires.map(wireEdge),
  }
}

/** toGraph is the PUT body: keys in docs/loop.md order, empty params and labels dropped, positions rounded. */
export function toGraph(nodes: OpNode[], edges: Edge[]): Graph {
  return {
    nodes: nodes.map(({ id, data, position }) => {
      const params = Object.fromEntries(Object.entries(data.params).filter(([, v]) => v !== undefined && v !== ''))
      return {
        id,
        type: data.type,
        ...(Object.keys(params).length ? { params } : {}),
        ...(data.label ? { label: data.label } : {}),
        x: Math.round(position.x),
        y: Math.round(position.y),
      }
    }),
    wires: edges.map((e) => ({ from: e.source, to: e.target, port: portOf(e.targetHandle) })),
  }
}

/** fits: a boolean (0/1) may feed a number input; a number may not feed a boolean one. */
export function fits(srcType: string, input: PortType): boolean {
  if (input === 'remote') return srcType === 'REMOTE'
  if (input === 'i2c') return srcType === 'I2C_RD'
  const out = opByName[srcType]?.out
  return input === 'any' || out === input || (out === 'bool' && input === 'num')
}

/**
 * canConnect is React Flow's isValidConnection: while dragging it refuses a wire whose types do not fit,
 * onto an input already wired, from a node to itself, or to a port the node lacks. Cycles are the server's.
 */
export function canConnect(nodes: OpNode[], edges: Edge[], c: Connection | Edge): boolean {
  const src = nodes.find((n) => n.id === c.source)
  const dst = nodes.find((n) => n.id === c.target)
  const port = dst && opByName[dst.data.type]?.ins[portOf(c.targetHandle)]
  if (!src || !dst || !port || src.id === dst.id) return false
  if (edges.some((e) => e.target === c.target && e.targetHandle === c.targetHandle)) return false
  return fits(src.data.type, port.type)
}

/** newNode is a type with no params yet, under the first free id: din1, din2, … */
export function newNode(type: string, nodes: OpNode[], position: { x: number; y: number }): OpNode {
  const base = type.toLowerCase()
  let i = 1
  while (nodes.some((n) => n.id === `${base}${i}`)) i++
  return { id: `${base}${i}`, type: 'op', position, data: { type, params: {}, label: '' } }
}

const isObj = (v: unknown): v is Record<string, unknown> => typeof v === 'object' && v !== null && !Array.isArray(v)

/** LoopFile is what export writes: the graph in the PUT /loop form, and the board it was drawn for. */
export type LoopFile = { format: 'machiot-loop'; version: 1; board: string; graph: Graph }

export const loopFile = (graph: Graph, board: string): LoopFile => ({ format: 'machiot-loop', version: 1, board, graph })

/**
 * parseLoopFile reads a loop file, or a bare graph (a PUT /loop body), and throws a readable Error on a bad
 * shape. It checks only enough for the canvas to draw it; the server checks the rest. board is absent for a bare graph.
 */
export function parseLoopFile(text: string): { graph: Graph; board?: string } {
  let v: unknown
  try {
    v = JSON.parse(text)
  } catch {
    throw new Error('Not a loop file: it is not JSON.')
  }
  if (isObj(v) && 'format' in v) {
    if (v.format !== 'machiot-loop') throw new Error('Not a loop file: unknown format.')
    if (v.version !== 1) throw new Error(`This loop file is version ${String(v.version)}; this dashboard reads version 1. Update Machiot to open it.`)
    if (typeof v.board !== 'string') throw new Error('Not a loop file: it needs a board.')
    return { graph: checkGraph(v.graph), board: v.board }
  }
  return { graph: checkGraph(v) }
}

function checkGraph(v: unknown): Graph {
  if (!isObj(v) || !Array.isArray(v.nodes) || !Array.isArray(v.wires)) throw new Error('Not a loop file: it needs nodes and wires.')
  const types = new Map<string, string>()
  for (const n of v.nodes) {
    if (!isObj(n) || typeof n.id !== 'string' || !n.id || typeof n.type !== 'string') throw new Error('Not a loop file: every node needs an id and a type.')
    if (!opByName[n.type]) throw new Error(`Not a loop file: node ${n.id} has unknown type ${n.type}.`)
    if (types.has(n.id)) throw new Error(`Not a loop file: node id ${n.id} is used twice.`)
    if ((n.params !== undefined && !isObj(n.params)) || (n.label !== undefined && typeof n.label !== 'string')) throw new Error(`Not a loop file: node ${n.id} is malformed.`)
    // Each param the inspector edits must have the kind its field reads: a number, a string, or a source object.
    const bad = isObj(n.params) && opByName[n.type].fields.some((f) => {
      const v = (n.params as Record<string, unknown>)[f.name]
      if (v === undefined) return false
      if (f.kind === 'int' || f.kind === 'hex' || f.kind === 'pin') return typeof v !== 'number'
      if (f.kind === 'source') return !isObj(v)
      return typeof v !== 'string'
    })
    if (bad) throw new Error(`Not a loop file: node ${n.id} has a malformed setting.`)
    if ((n.x !== undefined && typeof n.x !== 'number') || (n.y !== undefined && typeof n.y !== 'number')) throw new Error(`Not a loop file: node ${n.id} is malformed.`)
    types.set(n.id, n.type)
  }
  const inputs = new Set<string>()
  for (const w of v.wires) {
    if (!isObj(w) || typeof w.from !== 'string' || typeof w.to !== 'string' || !Number.isInteger(w.port)) throw new Error('Not a loop file: every wire needs from, to and port.')
    if (!types.has(w.from) || !types.has(w.to)) throw new Error('Not a loop file: a wire names a missing node.')
    // The canvas draws only wires into an existing input, one per input, never a node into itself.
    const ins = opByName[types.get(w.to)!].ins.length
    const into = `${w.to}.${String(w.port)}`
    if (w.from === w.to || (w.port as number) < 0 || (w.port as number) >= ins || inputs.has(into)) throw new Error(`Not a loop file: the wire from ${w.from} to ${w.to} input ${String(w.port)} cannot be drawn.`)
    inputs.add(into)
  }
  return v as Graph
}
