import { queryOptions } from '@tanstack/react-query'
import { api, unwrap } from './client'
import type { components, paths } from './schema'

export type Panel = components['schemas']['Panel']
export type PanelSummary = components['schemas']['PanelSummary']
export type PanelDoc = components['schemas']['PanelDoc']
export type PanelWidget = components['schemas']['PanelWidget']
export type PanelTarget = components['schemas']['PanelTarget']
export type SaveBody = paths['/api/v1/panels/{id}']['put']['requestBody']['content']['application/json']

/** panelsKey prefixes every panel query, so one invalidation refreshes the list and open panels. */
export const panelsKey = (orgId: string) => ['panels', orgId] as const
export const panelKey = (orgId: string, id: string) => [...panelsKey(orgId), id] as const

export const panelsQuery = (orgId: string) =>
  queryOptions({
    queryKey: panelsKey(orgId),
    queryFn: async (): Promise<PanelSummary[]> => unwrap(await api.GET('/api/v1/panels')).panels,
  })

export const panelQuery = (orgId: string, id: string) =>
  queryOptions({
    queryKey: panelKey(orgId, id),
    queryFn: async (): Promise<Panel> => unwrap(await api.GET('/api/v1/panels/{id}', { params: { path: { id } } })),
  })

export const createPanel = async (body: { name: string; icon?: string }) => unwrap(await api.POST('/api/v1/panels', { body }))
export const savePanel = async (id: string, body: SaveBody) =>
  unwrap(await api.PUT('/api/v1/panels/{id}', { params: { path: { id } }, body }))
export const deletePanel = async (id: string) => unwrap(await api.DELETE('/api/v1/panels/{id}', { params: { path: { id } } }))
export const orderPanels = async (ids: string[]) => unwrap(await api.PUT('/api/v1/panels/order', { body: { ids } }))

export type PanelSharing = components['schemas']['PanelSharing']
export type SharingBody = paths['/api/v1/panels/{id}/sharing']['put']['requestBody']['content']['application/json']

/** sharingKey sits under panelKey, so invalidating the panel refreshes its sharing too. */
export const sharingKey = (orgId: string, id: string) => [...panelKey(orgId, id), 'sharing'] as const

export const sharingQuery = (orgId: string, id: string) =>
  queryOptions({
    queryKey: sharingKey(orgId, id),
    queryFn: async (): Promise<PanelSharing> => unwrap(await api.GET('/api/v1/panels/{id}/sharing', { params: { path: { id } } })),
  })

export const putSharing = async (id: string, body: SharingBody): Promise<PanelSharing> =>
  unwrap(await api.PUT('/api/v1/panels/{id}/sharing', { params: { path: { id } }, body }))
export const regenerateLink = async (id: string): Promise<PanelSharing> =>
  unwrap(await api.POST('/api/v1/panels/{id}/sharing/regenerate', { params: { path: { id } } }))
