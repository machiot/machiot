import { infiniteQueryOptions } from '@tanstack/react-query'
import { api, unwrap } from './client'
import type { components } from './schema'

export type SecurityEvent = components['schemas']['Event']

export const securityKey = (orgId: string) => ['security', orgId] as const

/** securityQuery pages back through the log with 4b4's ?before cursor, 50 events a page. */
export const securityQuery = (orgId: string) =>
  infiniteQueryOptions({
    queryKey: securityKey(orgId),
    queryFn: async ({ pageParam }) =>
      unwrap(await api.GET('/api/v1/security-events', { params: { query: pageParam ? { before: pageParam } : {} } })),
    initialPageParam: '',
    // The server sends next = '' on the last page.
    getNextPageParam: (page) => page.next || undefined,
  })

/** eventLabels names every audit kind (4b4, 4c3, 6c, 6d). Add new kinds here and in docs/security.md. */
export const eventLabels: Record<string, string> = {
  login_succeeded: 'Signed in',
  login_failed: 'Sign-in failed',
  totp_enabled: '2FA turned on',
  totp_disabled: '2FA turned off',
  password_changed: 'Password changed',
  token_created: 'API token created',
  token_revoked: 'API token revoked',
  device_provisioned: 'Device added',
  device_revoked: 'Device revoked',
  device_renamed: 'Device renamed',
  user_added: 'User added',
  role_changed: 'Role changed',
  user_deleted: 'User deleted',
  firmware_uploaded: 'Firmware uploaded',
  ota_rollout_started: 'Rollout started',
  ota_rollout_cancelled: 'Rollout cancelled',
  i2c_bus_set: 'I2C bus set',
  i2c_bus_off: 'I2C bus off',
  i2c_device_attached: 'I2C device attached',
  i2c_device_detached: 'I2C device detached',
  i2c_stream_set: 'I2C stream set',
}

export const eventLabel = (kind: string) => eventLabels[kind] ?? kind
