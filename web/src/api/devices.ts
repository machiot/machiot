import { queryOptions } from '@tanstack/react-query'
import { boardOf } from './boards'
import { api, unwrap } from './client'
import type { components } from './schema'

export type Device = components['schemas']['Device']

// Every device-scoped key starts with devicesKey, so invalidating it
// refetches the fleet, each device and their pins.
export const devicesKey = (orgId: string) => ['devices', orgId] as const
export const deviceKey = (orgId: string, id: string) => ['devices', orgId, id] as const

/** capsOf is what the running image reports (hello.caps), or its board profile's caps before the first hello. */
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

/** renameDevice sets a device's display name (admin): 1 to 100 bytes after trimming. */
export async function renameDevice(id: string, name: string): Promise<Device> {
  return unwrap(await api.PATCH('/api/v1/devices/{id}', { params: { path: { id } }, body: { name } }))
}

/** revokeDevice revokes a device for good (admin); its credentials stop working. */
export async function revokeDevice(id: string): Promise<void> {
  unwrap(await api.DELETE('/api/v1/devices/{id}', { params: { path: { id } } }))
}

export type ProvisioningToken = { token: string; expires_at: string }

/** createProvisioningToken issues a one-time token (admin). Show it once; never store it. */
export async function createProvisioningToken(body: { board: string; name?: string }): Promise<ProvisioningToken> {
  return unwrap(await api.POST('/api/v1/provisioning-tokens', { body }))
}

/** DeviceSetup is what the USB flasher gives a board: the server URL, and a private CA (base64 DER) or "". */
export type DeviceSetup = { server_url: string; ca: string }

export async function getDeviceSetup(): Promise<DeviceSetup> {
  return unwrap(await api.GET('/api/v1/device-setup'))
}

/** listWifiNetworks lists the Wi-Fi names the server's computer sees; empty outside desktop mode or when the scan fails. */
export async function listWifiNetworks(): Promise<string[]> {
  return unwrap(await api.GET('/api/v1/wifi-networks')).networks
}

/** getFirmwareImage fetches the board's full flash image from the latest firmware release (admin). */
export async function getFirmwareImage(board: string): Promise<{ image: Uint8Array; version: string }> {
  const res = await api.GET('/api/v1/firmware-images/{board}', { params: { path: { board } }, parseAs: 'arrayBuffer' })
  const data = unwrap(res) as unknown as ArrayBuffer
  return { image: new Uint8Array(data), version: res.response.headers.get('X-Firmware-Version') ?? '' }
}
