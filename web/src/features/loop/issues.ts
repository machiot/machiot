import { ApiError } from '@/api/client'
import type { Graph, Loop } from '@/api/loop'
import { opByName, titleOf } from './ops'

/**
 * nodeName is what a problem calls a node: its label, else its kind's human name, with the graph id
 * added when another node shares that name. An id the graph lacks shows as itself.
 */
export function nodeName(g: Graph, id: string): string {
  const name = (n: Graph['nodes'][number]) => n.label || titleOf(n.type)
  const n = g.nodes.find((x) => x.id === id)
  if (!n) return id
  return g.nodes.some((x) => x !== n && name(x) === name(n)) ? `${name(n)} (${id})` : name(n)
}

/** NodeError is one problem; node is the graph id, absent for the whole graph. */
export type NodeError = { node?: string; msg: string }

/** missingInputs is the client check: every input that is not optional needs a wire. */
export function missingInputs(g: Graph): NodeError[] {
  return g.nodes.flatMap((n) =>
    (opByName[n.type]?.ins ?? []).flatMap((p, i) =>
      p.optional || g.wires.some((w) => w.to === n.id && w.port === i) ? [] : [{ node: n.id, msg: `input ${p.name} is not wired` }],
    ),
  )
}

/** compileErrors reads a failed PUT: a 422 compile_failed lists details.errors; anything else is its message. */
export function compileErrors(e: unknown): NodeError[] {
  if (!(e instanceof Error)) return [{ msg: String(e) }]
  const errs = e instanceof ApiError ? (e.details as { errors?: { node?: string; msg: string }[] } | undefined)?.errors : undefined
  if (!errs?.length) return [{ msg: e.message }]
  return errs.map((x) => (x.node ? { node: x.node, msg: x.msg } : { msg: x.msg }))
}

export type Status = { text: string; tone: 'success' | 'warning' | 'error' | 'secondary' }

/**
 * statusOf is the badge. What the device reports comes first: VM firmware needs a redeploy
 * and a fault shows its reason. Then whether the device runs this graph: never deployed since the last
 * save, deployed but not reported yet, or running or stopped.
 */
export function statusOf(loop: Loop | null): Status | undefined {
  if (!loop) return undefined
  if (loop.reported_state === 'legacy') return { text: 'redeploy needed', tone: 'warning' }
  if (loop.reported_state === 'fault') return { text: loop.reported_r ? `faulted: ${loop.reported_r}` : 'faulted', tone: 'error' }
  if (loop.firmware_id === null) return { text: 'not deployed', tone: 'warning' }
  if (loop.reported_id !== loop.source_id) return { text: 'pending deploy', tone: 'warning' }
  return loop.reported_state === 'run' ? { text: 'running', tone: 'success' } : { text: 'stopped', tone: 'secondary' }
}

/** byNode is the editor's errors prop: one text per node, its messages joined. */
export function byNode(errs: NodeError[]): Record<string, string> {
  const m: Record<string, string> = {}
  for (const e of errs) if (e.node) m[e.node] = m[e.node] ? `${m[e.node]}; ${e.msg}` : e.msg
  return m
}
