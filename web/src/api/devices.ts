import { queryOptions } from '@tanstack/react-query'
import { boardOf } from './boards'
import { api, unwrap } from './client'
import type { components } from './schema'

export type Device = components['schemas']['Device']

export const devicesKey = (orgId: string) => ['devices', orgId] as const
export const deviceKey = (orgId: string, id: string) => ['devices', orgId, id] as const

export const capsOf = (d: Device): string[] => d.caps ?? boardOf(d.board)?.caps ?? []

export const devicesQuery = (orgId: string) =>
  queryOptions({
    queryKey: devicesKey(orgId),
    queryFn: async (): Promise<Device[]> => unwrap(await api.GET('/api/v1/devices')).devices,
  })

export const deviceQuery = (orgId: string, id: string) =>
  queryOptions({
    queryKey: deviceKey(orgId, id),
    queryFn: async (): Promise<Device> => unwrap(await api.GET('/api/v1/devices/{id}', { params: { path: { id } } })),
  })

export async function renameDevice(id: string, name: string): Promise<Device> {
  return unwrap(await api.PATCH('/api/v1/devices/{id}', { params: { path: { id } }, body: { name } }))
}

export async function revokeDevice(id: string): Promise<void> {
  unwrap(await api.DELETE('/api/v1/devices/{id}', { params: { path: { id } } }))
}

export type ProvisioningToken = { token: string; expires_at: string }

export async function createProvisioningToken(body: { board: string; name?: string }): Promise<ProvisioningToken> {
  return unwrap(await api.POST('/api/v1/provisioning-tokens', { body }))
}

export type DeviceSetup = { server_url: string; ca: string }

export async function getDeviceSetup(): Promise<DeviceSetup> {
  return unwrap(await api.GET('/api/v1/device-setup'))
}

export async function listWifiNetworks(): Promise<string[]> {
  return unwrap(await api.GET('/api/v1/wifi-networks')).networks
}

export async function getFirmwareImage(board: string): Promise<{ image: Uint8Array; version: string }> {
  const res = await api.GET('/api/v1/firmware-images/{board}', { params: { path: { board } }, parseAs: 'arrayBuffer' })
  const data = unwrap(res) as unknown as ArrayBuffer
  return { image: new Uint8Array(data), version: res.response.headers.get('X-Firmware-Version') ?? '' }
}
