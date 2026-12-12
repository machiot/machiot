import { queryOptions } from '@tanstack/react-query'
import { api, unwrap } from './client'
import type { paths } from './schema'

type Reply = paths['/api/v1/devices/{id}/telemetry']['get']['responses'][200]['content']['application/json']
export type Series = Reply['series'][number]

export const telemetryPrefix = (orgId: string, deviceId: string) => ['devices', orgId, deviceId, 'telemetry'] as const
export const telemetryKey = (orgId: string, deviceId: string, keys: string[], range: number) =>
  [...telemetryPrefix(orgId, deviceId), range, ...keys] as const

export const stepFor = (range: number) => (range <= 900 ? undefined : Math.round(range / 240))

export const seriesQuery = (orgId: string, deviceId: string, keys: string[], range: number) =>
  queryOptions({
    queryKey: telemetryKey(orgId, deviceId, keys, range),
    queryFn: async (): Promise<Series[]> => {
      const from = new Date(Date.now() - range * 1000).toISOString()
      const r = unwrap(
        await api.GET('/api/v1/devices/{id}/telemetry', {
          params: { path: { id: deviceId }, query: { key: keys, from, step: stepFor(range) } },
        }),
      )
      return keys.map((k) => r.series.find((s) => s.key === k) ?? { key: k, points: [] })
    },
    staleTime: Infinity,
    enabled: keys.length > 0,
  })

export const telemetryKeysKey = (orgId: string, deviceId: string) => ['devices', orgId, deviceId, 'telemetry-keys'] as const

export const telemetryKeysQuery = (orgId: string, deviceId: string) =>
  queryOptions({
    queryKey: telemetryKeysKey(orgId, deviceId),
    queryFn: async (): Promise<string[]> =>
      unwrap(await api.GET('/api/v1/devices/{id}/telemetry/keys', { params: { path: { id: deviceId } } })).keys ?? [],
    staleTime: Infinity,
  })

export function appendLive(
  series: Series[] | undefined,
  ts: number,
  values: Record<string, number>,
  range: number,
): Series[] | undefined {
  if (!series) return series
  const cut = (ts - range) * 1000
  const at = new Date(ts * 1000).toISOString()
  const step = stepFor(range)
  return series.map((s) => {
    if (!(s.key in values)) return s
    const kept = s.points.filter((p) => Date.parse(p.ts) >= cut)
    const last = kept.at(-1)
    if (step && last && ts * 1000 - Date.parse(last.ts) < step * 1000) {
      return { ...s, points: [...kept.slice(0, -1), { ts: last.ts, v: values[s.key] }] }
    }
    return { ...s, points: [...kept, { ts: at, v: values[s.key] }] }
  })
}
