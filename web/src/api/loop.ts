import { queryOptions } from '@tanstack/react-query'
import type { Params } from '@/features/loop/ops'
import { ApiError, api, unwrap } from './client'
import type { components } from './schema'

/** Loop is the saved loop: graph, desired run, params, slots, the generated source's id, and what the device reports (21e). */
export type Loop = components['schemas']['Loop']

/** Graph is the editor's saved form, as GET and PUT /loop carry it (docs/loop.md §Graph). */
export type GraphNode = { id: string; type: string; params?: Params; label?: string; x?: number; y?: number }
export type Wire = { from: string; to: string; port: number }
export type Graph = { nodes: GraphNode[]; wires: Wire[] }

export const loopKey = (orgId: string, id: string) => ['devices', orgId, id, 'loop'] as const

/** loopQuery is the device's loop, or null when it has none yet (404). */
export const loopQuery = (orgId: string, id: string) =>
  queryOptions({
    queryKey: loopKey(orgId, id),
    queryFn: async (): Promise<Loop | null> => {
      try {
        return unwrap(await api.GET('/api/v1/devices/{id}/loop', { params: { path: { id } } }))
      } catch (e) {
        if (e instanceof ApiError && e.status === 404) return null
        throw e
      }
    },
  })

// The schema types graph as an opaque object; the server checks its shape.
/** graphOf is the loop's graph, or an empty one. */
export const graphOf = (l: Loop | null): Graph => (l?.graph as unknown as Graph | undefined) ?? { nodes: [], wires: [] }

/** LoopCheck is a dry-run PUT's reply: the generated source's id and size, and the warnings. */
export type LoopCheck = components['schemas']['LoopCheck']

/** putLoop compiles and saves g (nothing reaches the device until a deploy), or with dryRun only compiles it. */
export async function putLoop(id: string, g: Graph, dryRun: true): Promise<LoopCheck>
export async function putLoop(id: string, g: Graph, dryRun?: false): Promise<Loop>
export async function putLoop(id: string, g: Graph, dryRun = false): Promise<Loop | LoopCheck> {
  const r = unwrap(
    await api.PUT('/api/v1/devices/{id}/loop', {
      params: { path: { id }, query: dryRun ? { dry_run: '1' } : undefined },
      body: g as unknown as Loop['graph'],
    }),
  )
  return r as Loop | LoopCheck // the schema says oneOf; dry_run picks which
}

/** setLoopRun starts or stops the loop built into the device's image (loop.run / loop.stop). */
export async function setLoopRun(id: string, run: boolean): Promise<Loop> {
  const path = run ? '/api/v1/devices/{id}/loop/run' : '/api/v1/devices/{id}/loop/stop'
  return unwrap(await api.POST(path, { params: { path: { id } } }))
}

/** putLoopInput presses a pin the loop reads (loop.force), as the physical input would; null lets go. */
export async function putLoopInput(id: string, pin: number, value: number | null): Promise<void> {
  unwrap(await api.PUT('/api/v1/devices/{id}/loop/inputs/{pin}', { params: { path: { id, pin } }, body: { value } }))
}

/** putLoopParam sets one PARAM on the stored loop and, through loop.param, on the device (17i). */
export async function putLoopParam(id: string, name: string, value: number): Promise<Loop> {
  return unwrap(await api.PUT('/api/v1/devices/{id}/loop/params/{name}', { params: { path: { id, name } }, body: { value } }))
}
