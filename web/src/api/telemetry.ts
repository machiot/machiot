import { queryOptions } from '@tanstack/react-query'
import { api, unwrap } from './client'
import type { paths } from './schema'

type Reply = paths['/api/v1/devices/{id}/telemetry']['get']['responses'][200]['content']['application/json']
export type Series = Reply['series'][number]

export const telemetryPrefix = (orgId: string, deviceId: string) => ['devices', orgId, deviceId, 'telemetry'] as const
/** telemetryKey puts the range at index 4; the live append reads it there to trim. */
export const telemetryKey = (orgId: string, deviceId: string, keys: string[], range: number) =>
  [...telemetryPrefix(orgId, deviceId), range, ...keys] as const

/** stepFor is raw points up to 15 minutes, then about 240 buckets per chart. */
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
      // The server sorts by key and may leave out a key with no points: answer in request order.
      return keys.map((k) => r.series.find((s) => s.key === k) ?? { key: k, points: [] })
    },
    // Live telemetry and stats events append; a socket reconnect invalidates.
    staleTime: Infinity,
    enabled: keys.length > 0,
  })

export const telemetryKeysKey = (orgId: string, deviceId: string) => ['devices', orgId, deviceId, 'telemetry-keys'] as const

export const telemetryKeysQuery = (orgId: string, deviceId: string) =>
  queryOptions({
    queryKey: telemetryKeysKey(orgId, deviceId),
    queryFn: async (): Promise<string[]> =>
      unwrap(await api.GET('/api/v1/devices/{id}/telemetry/keys', { params: { path: { id: deviceId } } })).keys ?? [],
    // A live value with an unknown key invalidates it (applyEvent).
    staleTime: Infinity,
  })

/** appendLive adds one live report to the series it has values for and drops points older than the range. */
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
    // Inside the last point's bucket: replace it, so a bucketed series does not grow by one point per report.
    if (step && last && ts * 1000 - Date.parse(last.ts) < step * 1000) {
      return { ...s, points: [...kept.slice(0, -1), { ts: last.ts, v: values[s.key] }] }
    }
    return { ...s, points: [...kept, { ts: at, v: values[s.key] }] }
  })
}
