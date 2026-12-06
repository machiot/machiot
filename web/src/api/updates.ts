import { queryOptions } from '@tanstack/react-query'
import { api, unwrap } from './client'
import type { components } from './schema'

export type UpdateStatus = components['schemas']['UpdateStatus']
export type UpdateInstallResult = components['schemas']['UpdateInstallResult']

export const updatesKey = ['updates'] as const

/** updatesQuery reads server update status for admins; returns null when unavailable (404/403). */
export const updatesQuery = (enabled = true) =>
  queryOptions({
    queryKey: updatesKey,
    queryFn: async (): Promise<UpdateStatus | null> => {
      const res = await api.GET('/api/v1/updates')
      return res.data ?? null
    },
    enabled,
    retry: false,
    refetchInterval: (q) => {
      const s = q.state.data?.state
      // Slow poll otherwise: the server checks and auto-downloads on its own.
      return s === 'downloading' || s === 'checking' ? 1000 : 60_000
    },
  })

export async function checkUpdates(): Promise<UpdateStatus> {
  return unwrap(await api.POST('/api/v1/updates/check'))
}

export async function downloadUpdate(): Promise<UpdateStatus> {
  return unwrap(await api.POST('/api/v1/updates/download'))
}

export async function installUpdate(): Promise<UpdateInstallResult> {
  return unwrap(await api.POST('/api/v1/updates/install'))
}

export async function setUpdatePrefs(auto_download: boolean): Promise<UpdateStatus> {
  return unwrap(await api.PATCH('/api/v1/updates', { body: { auto_download } }))
}
