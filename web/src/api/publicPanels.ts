import { queryOptions } from '@tanstack/react-query'
import { api, unwrap } from './client'
import type { components } from './schema'

export type PublicPanel = components['schemas']['PublicPanel']
export type PublicWidget = components['schemas']['PublicWidget']
export type PublicTarget = components['schemas']['PublicTarget']

export const publicPanelKey = (token: string) => ['public-panel', token] as const

export const publicPanelQuery = (token: string) =>
  queryOptions({
    queryKey: publicPanelKey(token),
    queryFn: async (): Promise<PublicPanel> => unwrap(await api.GET('/api/v1/public/panels/{token}', { params: { path: { token } } })),
    retry: false,
  })

export const unlockPanel = async (token: string, password: string) =>
  unwrap(await api.POST('/api/v1/public/panels/{token}/unlock', { params: { path: { token } }, body: { password } }))

export const actWidget = async (token: string, wid: string, body: { value?: number; release?: boolean }) =>
  unwrap(await api.POST('/api/v1/public/panels/{token}/widgets/{wid}/act', { params: { path: { token, wid } }, body }))

export const publicSeriesQuery = (token: string, wid: string) =>
  queryOptions({
    queryKey: [...publicPanelKey(token), 'series', wid] as const,
    queryFn: async () =>
      unwrap(await api.GET('/api/v1/public/panels/{token}/widgets/{wid}/series', { params: { path: { token, wid } } })).series,
    refetchInterval: 30_000,
  })

export const publicLiveURL = (token: string) =>
  `${location.protocol === 'https:' ? 'wss' : 'ws'}://${location.host}/api/v1/public/panels/${encodeURIComponent(token)}/live`
