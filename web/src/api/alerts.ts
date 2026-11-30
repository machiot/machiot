import { queryOptions } from '@tanstack/react-query'
import { api, unwrap } from './client'
import type { components } from './schema'

export type Alert = components['schemas']['Alert']

export const alertsKey = (orgId: string, deviceId: string) => ['devices', orgId, deviceId, 'alerts'] as const

export const alertsQuery = (orgId: string, deviceId: string) =>
  queryOptions({
    queryKey: alertsKey(orgId, deviceId),
    // ponytail: the newest 50 only; page with `before` when a device keeps more worth reading.
    queryFn: async (): Promise<Alert[]> =>
      unwrap(await api.GET('/api/v1/alerts', { params: { query: { device: deviceId, limit: 50 } } })).alerts ?? [],
    // Live `alert` events invalidate it.
    staleTime: Infinity,
  })

export async function ackAlert(id: string): Promise<Alert> {
  return unwrap(await api.POST('/api/v1/alerts/{id}/ack', { params: { path: { id } } }))
}
