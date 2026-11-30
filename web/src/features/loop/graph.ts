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
