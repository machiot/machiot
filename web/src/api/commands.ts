import { queryOptions, type QueryClient, useMutation, useQueries, useQueryClient } from '@tanstack/react-query'
import { useOrgId } from '@/app/session'
import { api, unwrap } from './client'
import { pinsKey, type Pin } from './pins'
import type { components, paths } from './schema'

export type Command = components['schemas']['Command']
export type CommandStatus = Pick<Command, 'id' | 'status' | 'reason'>
export type SendBody = paths['/api/v1/devices/{id}/commands']['post']['requestBody']['content']['application/json']

export const commandKey = (orgId: string, deviceId: string, id: string) =>
  ['devices', orgId, deviceId, 'commands', id] as const

export const commandQuery = (orgId: string, deviceId: string, id: string) =>
  queryOptions({
    queryKey: commandKey(orgId, deviceId, id),
    queryFn: async (): Promise<CommandStatus> =>
      unwrap(await api.GET('/api/v1/commands/{id}', { params: { path: { id } } })),
    staleTime: Infinity,
  })

export const commandsKey = (orgId: string, deviceId: string) => ['devices', orgId, deviceId, 'commands'] as const

export const commandsQuery = (orgId: string, deviceId: string) =>
  queryOptions({
    queryKey: commandsKey(orgId, deviceId),
    queryFn: async (): Promise<Command[]> =>
      unwrap(await api.GET('/api/v1/devices/{id}/commands', { params: { path: { id: deviceId } } })).commands,
  })

export async function sendCommand(deviceId: string, body: SendBody): Promise<Command> {
  return unwrap(await api.POST('/api/v1/devices/{id}/commands', { params: { path: { id: deviceId } }, body }))
}

export type Want = { p: number; mode: string; value: number | null | undefined }

export function desired(body: SendBody): Want | undefined {
  const a = (body.args ?? {}) as { p: number; v?: number | boolean; m?: string; duty?: number }
  switch (body.name) {
    case 'pin.write':
      return { p: a.p, mode: 'output', value: Number(a.v) }
    case 'pwm.set':
      return { p: a.p, mode: 'pwm', value: a.duty }
    case 'pin.mode':
      return { p: a.p, mode: a.m ?? '', value: undefined }
  }
  return undefined
}

export function withDesired(pins: Pin[] | undefined, w: Want): Pin[] | undefined {
  return pins?.map((x) =>
    x.pin !== w.p ? x : { ...x, mode: w.mode, value: w.value ?? (x.mode === w.mode ? x.value : null), pending: true },
  )
}

export async function sendPinCommand(qc: QueryClient, orgId: string, deviceId: string, body: SendBody): Promise<Command> {
  const key = pinsKey(orgId, deviceId)
  const w = desired(body)
  let prev: Pin[] | undefined
  if (w) {
    await qc.cancelQueries({ queryKey: key })
    prev = qc.getQueryData<Pin[]>(key)
    qc.setQueryData<Pin[]>(key, (p) => withDesired(p, w))
  }
  try {
    const c = await sendCommand(deviceId, body)
    qc.setQueryData<CommandStatus>(commandKey(orgId, deviceId, c.id), (old) => old ?? c)
    return c
  } catch (e) {
    if (prev) {
      qc.setQueryData(key, prev)
      void qc.invalidateQueries({ queryKey: key })
    }
    throw e
  }
}

export function useSendCommand(deviceId: string) {
  const qc = useQueryClient()
  const orgId = useOrgId()
  return useMutation({ mutationFn: (body: SendBody) => sendPinCommand(qc, orgId, deviceId, body) })
}

export type Outcome = CommandStatus & { result?: unknown }

export function useCommandResults(deviceId: string, ids: string[]): (Outcome | undefined)[] {
  const orgId = useOrgId()
  const statuses = useQueries({ queries: ids.map((id) => ({ ...commandQuery(orgId, deviceId, id), enabled: id !== '' })) })
  const fulls = useQueries({
    queries: ids.map((id, i) => ({
      queryKey: [...commandKey(orgId, deviceId, id), 'result'],
      queryFn: async (): Promise<Command> => unwrap(await api.GET('/api/v1/commands/{id}', { params: { path: { id } } })),
      enabled: statuses[i].data !== undefined && statuses[i].data.status !== 'pending',
      staleTime: Infinity,
    })),
  })
  return ids.map((id, i) => (id === '' ? undefined : (fulls[i].data ?? statuses[i].data)))
}

export const useCommandResult = (deviceId: string, id: string): Outcome | undefined => useCommandResults(deviceId, [id])[0]
