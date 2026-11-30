import { queryOptions } from '@tanstack/react-query'
import type { Role } from './auth'
import { api, unwrap } from './client'
import type { components, paths } from './schema'

export type User = components['schemas']['User']
export type Token = components['schemas']['Token']
export type NewUser = paths['/api/v1/users']['post']['requestBody']['content']['application/json']
export type NewToken = paths['/api/v1/tokens']['post']['requestBody']['content']['application/json']

export const usersKey = (orgId: string) => ['users', orgId] as const
export const tokensKey = (orgId: string) => ['tokens', orgId] as const

export const usersQuery = (orgId: string) =>
  queryOptions({
    queryKey: usersKey(orgId),
    queryFn: async (): Promise<User[]> => unwrap(await api.GET('/api/v1/users')).users,
  })

export async function addUser(body: NewUser): Promise<User> {
  return unwrap(await api.POST('/api/v1/users', { body }))
}

/** setUserRole with 'owner' transfers ownership: the caller becomes an admin (4c3). */
export async function setUserRole(id: string, role: Role): Promise<User> {
  return unwrap(await api.PATCH('/api/v1/users/{id}', { params: { path: { id } }, body: { role } }))
}

/** scopes copies users.Scopes (4b2). A token also needs its user's role for each route. */
export const scopes = [
  { id: 'devices:read', text: 'read devices, pins, presence and commands' },
  { id: 'devices:write', text: 'add, rename and delete devices (admin)' },
  { id: 'commands:write', text: 'send commands and set pins (operator)' },
  { id: 'telemetry:read', text: 'read telemetry and task-manager stats' },
  { id: 'ota:write', text: 'upload firmware (admin), start or cancel rollouts (operator); CI uploads of machiotsign-signed images' },
] as const

export const tokensQuery = (orgId: string) =>
  queryOptions({
    queryKey: tokensKey(orgId),
    queryFn: async (): Promise<Token[]> => unwrap(await api.GET('/api/v1/tokens')).tokens,
  })

/** createToken's reply is the only place the secret ever appears. */
export async function createToken(body: NewToken): Promise<{ token: Token; secret: string }> {
  return unwrap(await api.POST('/api/v1/tokens', { body }))
}

export async function revokeToken(id: string): Promise<void> {
  unwrap(await api.DELETE('/api/v1/tokens/{id}', { params: { path: { id } } }))
}

export async function deleteUser(id: string): Promise<void> {
  unwrap(await api.DELETE('/api/v1/users/{id}', { params: { path: { id } } }))
}
