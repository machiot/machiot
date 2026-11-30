import { queryOptions } from '@tanstack/react-query'
import { api, unwrap } from './client'
import type { components } from './schema'

export type Firmware = components['schemas']['Firmware']
export type Rollout = components['schemas']['Rollout']
export type OtaJob = components['schemas']['OtaJob']
export type JobStatus = OtaJob['status']

/** maxImage is the server's ota.MaxImage; checked here only to fail before a 4 MiB upload. */
export const maxImage = 4 << 20

export const otaKey = (orgId: string) => ['ota', orgId] as const
export const firmwareKey = (orgId: string) => [...otaKey(orgId), 'firmware'] as const
export const rolloutsKey = (orgId: string) => [...otaKey(orgId), 'rollouts'] as const
export const rolloutKey = (orgId: string, id: string) => [...rolloutsKey(orgId), id] as const
export const jobsKey = (orgId: string, id: string) => [...rolloutKey(orgId, id), 'jobs'] as const

export const firmwareQuery = (orgId: string) =>
  queryOptions({
    queryKey: firmwareKey(orgId),
    // No live event for uploads, and `curl` uploads happen too: keep the default staleTime.
    queryFn: async (): Promise<Firmware[]> => unwrap(await api.GET('/api/v1/firmware')).firmware,
  })

// The rollout queries change only through `ota` events and reconnects, which invalidate them.
export const rolloutsQuery = (orgId: string) =>
  queryOptions({
    queryKey: rolloutsKey(orgId),
    queryFn: async (): Promise<Rollout[]> => unwrap(await api.GET('/api/v1/rollouts')).rollouts,
    staleTime: Infinity,
  })

export const rolloutQuery = (orgId: string, id: string) =>
  queryOptions({
    queryKey: rolloutKey(orgId, id),
    queryFn: async (): Promise<Rollout> => unwrap(await api.GET('/api/v1/rollouts/{id}', { params: { path: { id } } })),
    staleTime: Infinity,
  })

export const jobsQuery = (orgId: string, id: string) =>
  queryOptions({
    queryKey: jobsKey(orgId, id),
    // ponytail: no paging (6d); fine up to a few thousand devices per rollout.
    queryFn: async (): Promise<OtaJob[]> =>
      unwrap(await api.GET('/api/v1/rollouts/{id}/jobs', { params: { path: { id } } })).jobs,
    staleTime: Infinity,
  })

const read = <T,>(f: File, m: 'readAsText' | 'readAsArrayBuffer') =>
  new Promise<T>((ok, no) => {
    const r = new FileReader()
    r.onload = () => ok(r.result as T)
    r.onerror = () => no(r.error)
    r[m](f)
  })

/** uploadFirmware sends the raw image; the signature is the .sig file machiotsign wrote (base64 DER). */
export async function uploadFirmware(f: { board: string; version: string; image: File; sig: File }): Promise<Firmware> {
  const sig = (await read<string>(f.sig, 'readAsText')).trim()
  const bytes = new Uint8Array(await read<ArrayBuffer>(f.image, 'readAsArrayBuffer'))
  return unwrap(
    await api.POST('/api/v1/firmware', {
      params: { query: { board: f.board, version: f.version }, header: { 'X-Signature': sig } },
      // The schema types a binary body as a string; send the bytes untouched.
      body: bytes as unknown as string,
      bodySerializer: (b) => b,
      headers: { 'Content-Type': 'application/octet-stream' },
    }),
  )
}

export async function createRollout(firmwareId: string, devices: string[]): Promise<Rollout> {
  const body = devices.length ? { firmware_id: firmwareId, devices } : { firmware_id: firmwareId }
  return unwrap(await api.POST('/api/v1/rollouts', { body }))
}

export async function cancelRollout(id: string): Promise<Rollout> {
  return unwrap(await api.POST('/api/v1/rollouts/{id}/cancel', { params: { path: { id } } }))
}

/** progress counts finished jobs: everything except queued and sent. */
export function progress(r: Rollout): { done: number; total: number } {
  const total = Object.values(r.jobs).reduce((a, n) => a + n, 0)
  return { done: total - (r.jobs.queued ?? 0) - (r.jobs.sent ?? 0), total }
}
