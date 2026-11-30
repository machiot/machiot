import { queryOptions } from '@tanstack/react-query'
import { ApiError, api, unwrap } from './client'
import { deviceKey } from './devices'
import type { components } from './schema'

/** Recipe is what a deploy builds; Deploy is one build-and-flash of a device. */
export type Recipe = components['schemas']['Recipe']
export type Deploy = components['schemas']['Deploy']
export type Feature = Recipe['features'][number]
export type Stage = Deploy['stage']

export const features: { id: Feature; label: string }[] = [
  { id: 'pins', label: 'Pins' },
  { id: 'telem', label: 'Telemetry' },
  { id: 'taskman', label: 'Task manager' },
  { id: 'i2c', label: 'I2C' },
]
export const transports: Recipe['transport'][] = ['mqtt', 'ws', 'http']

export const presets: Record<'minimal' | 'standard', { features: Feature[]; log: 0 | 1 }> = {
  minimal: { features: ['pins'], log: 0 },
  standard: { features: ['pins', 'telem', 'taskman', 'i2c'], log: 1 },
}

const same = (a: Feature[], b: Feature[]) => a.length === b.length && a.every((f) => b.includes(f))

/** presetOf names the preset r matches, ignoring feature order; anything else is custom. */
export function presetOf(r: Recipe): keyof typeof presets | 'custom' {
  for (const [name, p] of Object.entries(presets) as [keyof typeof presets, (typeof presets)['minimal']][])
    if (same(r.features, p.features) && r.log === p.log) return name
  return 'custom'
}

/** emitsTelem is whether a loop graph has an EMIT_TELEM node: checkEmits refuses it into a build with telem off. */
export const emitsTelem = (g: { nodes: { type: string }[] }) => g.nodes.some((n) => n.type === 'EMIT_TELEM')

/** conflicts is the recipe rules the server would refuse with 400 invalid_recipe, as sentences. emits is emitsTelem of the loop. */
export function conflicts(r: Recipe, loop: boolean, emits = false): string[] {
  const out: string[] = []
  if (loop && r.features.includes('pins')) out.push('Pins and a loop cannot share a build: the loop owns the pins.')
  if (loop && emits && !r.features.includes('telem')) out.push('The loop sends telemetry, so the build needs Telemetry on.')
  return out
}

/** defaultRecipe is the device's last deploy's recipe, else standard over MQTT that accepts the build key. */
export const defaultRecipe = (board: string, last: Deploy | null | undefined): Recipe =>
  last?.recipe ?? { board, transport: 'mqtt', ...presets.standard, accept_build_key: true }

/** loopRecipe is r without pins, which a loop build cannot carry. */
export const loopRecipe = (r: Recipe): Recipe => ({ ...r, features: r.features.filter((f) => f !== 'pins') })

export const deployKey = (orgId: string, id: string) => [...deviceKey(orgId, id), 'deploy'] as const

/** deployRunning is the stages a deploy is still in: its progress shows until it is done or failed. */
export const deployRunning = new Set<Stage>(['queued', 'building', 'signing', 'flashing', 'verifying'])

/**
 * deployQuery is the device's latest deploy, or null when it has none (404). The live event comes only
 * on a stage change, so the build log is polled while it builds.
 */
export const deployQuery = (orgId: string, id: string) =>
  queryOptions({
    queryKey: deployKey(orgId, id),
    queryFn: async (): Promise<Deploy | null> => {
      try {
        return unwrap(await api.GET('/api/v1/devices/{id}/deploy', { params: { path: { id } } }))
      } catch (e) {
        if (e instanceof ApiError && e.status === 404) return null
        throw e
      }
    },
    refetchInterval: (q) => (q.state.data?.stage === 'building' ? 2000 : false),
  })

/** startDeploy builds recipe, with the saved loop when loop is true, and flashes it (202). */
export async function startDeploy(id: string, recipe: Recipe, loop: boolean): Promise<Deploy> {
  return unwrap(await api.POST('/api/v1/devices/{id}/deploys', { params: { path: { id } }, body: { recipe, loop } }))
}
