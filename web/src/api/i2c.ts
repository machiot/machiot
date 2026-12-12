import { queryOptions, useMutation, useQueryClient } from '@tanstack/react-query'
import { useOrgId } from '@/app/session'
import { api, unwrap } from './client'
import { pinsKey } from './pins'
import type { Command } from './commands'
import type { components } from './schema'

export type Bus = components['schemas']['Bus']
export type I2cBus = components['schemas']['I2CBus']
export type I2cDevice = components['schemas']['I2CDevice']

export const busKey = (orgId: string, id: string) => [...pinsKey(orgId, id), 'i2c'] as const
export const i2cDevicesKey = (orgId: string, id: string) => [...busKey(orgId, id), 'devices'] as const

export const busQuery = (orgId: string, id: string) =>
  queryOptions({
    queryKey: busKey(orgId, id),
    queryFn: async (): Promise<Bus> => unwrap(await api.GET('/api/v1/devices/{id}/i2c', { params: { path: { id } } })),
  })

export const i2cDevicesQuery = (orgId: string, id: string) =>
  queryOptions({
    queryKey: i2cDevicesKey(orgId, id),
    queryFn: async (): Promise<I2cDevice[]> =>
      unwrap(await api.GET('/api/v1/devices/{id}/i2c/devices', { params: { path: { id } } })).devices,
  })

export function usePutBus(deviceId: string) {
  const qc = useQueryClient()
  const orgId = useOrgId()
  return useMutation({
    mutationFn: async (b: I2cBus): Promise<Bus> =>
      unwrap(await api.PUT('/api/v1/devices/{id}/i2c', { params: { path: { id: deviceId } }, body: b })),
    onSuccess: (bus) => qc.setQueryData(busKey(orgId, deviceId), bus),
  })
}

export function useDeleteBus(deviceId: string) {
  const qc = useQueryClient()
  const orgId = useOrgId()
  return useMutation({
    mutationFn: async (): Promise<Bus> =>
      unwrap(await api.DELETE('/api/v1/devices/{id}/i2c', { params: { path: { id: deviceId } } })),
    onSuccess: (bus) => qc.setQueryData(busKey(orgId, deviceId), bus),
  })
}

export function useAttach(deviceId: string) {
  const qc = useQueryClient()
  const orgId = useOrgId()
  return useMutation({
    mutationFn: async (body: { addr: number; driver: I2cDevice['driver'] }): Promise<I2cDevice> =>
      unwrap(await api.POST('/api/v1/devices/{id}/i2c/devices', { params: { path: { id: deviceId } }, body })),
    onSuccess: () => qc.invalidateQueries({ queryKey: i2cDevicesKey(orgId, deviceId) }),
  })
}

export function useDetach(deviceId: string) {
  const qc = useQueryClient()
  const orgId = useOrgId()
  return useMutation({
    mutationFn: async (addr: number): Promise<void> => {
      unwrap(await api.DELETE('/api/v1/devices/{id}/i2c/devices/{addr}', { params: { path: { id: deviceId, addr } } }))
    },
    onSuccess: () => qc.invalidateQueries({ queryKey: i2cDevicesKey(orgId, deviceId) }),
  })
}

export function useSetStream(deviceId: string, addr: number) {
  const qc = useQueryClient()
  const orgId = useOrgId()
  return useMutation({
    mutationFn: async (body: { stream_ms?: number | null; range?: number }): Promise<I2cDevice> =>
      unwrap(
        await api.PATCH('/api/v1/devices/{id}/i2c/devices/{addr}', { params: { path: { id: deviceId, addr } }, body }),
      ),
    onSuccess: () => qc.invalidateQueries({ queryKey: i2cDevicesKey(orgId, deviceId) }),
  })
}

export function useSendText(deviceId: string, addr: number) {
  return useMutation({
    mutationFn: async (body: { lines: string[]; backlight?: boolean }): Promise<Command[]> =>
      unwrap(await api.POST('/api/v1/devices/{id}/i2c/devices/{addr}/text', { params: { path: { id: deviceId, addr } }, body }))
        .commands,
  })
}
