import { queryOptions } from '@tanstack/react-query'
import { api, unwrap } from './client'
import type { components } from './schema'

/** Pin is desired (mode, value) against reported state; pending is the server's verdict. */
export type Pin = components['schemas']['Pin']

export const pinsKey = (orgId: string, id: string) => ['devices', orgId, id, 'pins'] as const

export const pinsQuery = (orgId: string, id: string) =>
  queryOptions({
    queryKey: pinsKey(orgId, id),
    queryFn: async (): Promise<Pin[]> =>
      unwrap(await api.GET('/api/v1/devices/{id}/pins', { params: { path: { id } } })).pins,
  })
