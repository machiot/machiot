import { queryOptions, useMutation, useQueryClient } from '@tanstack/react-query'
import { api, setCsrf, unwrap } from './client'
import type { components, paths } from './schema'

export type Session = components['schemas']['Session']
export type Role = components['schemas']['Role']
export type LoginBody = paths['/api/v1/auth/login']['post']['requestBody']['content']['application/json']

export const meKey = ['auth', 'me'] as const

/** meQuery is the current session, or null when signed out. */
export const meQuery = queryOptions({
  queryKey: meKey,
  queryFn: async (): Promise<Session | null> => {
    const res = await api.GET('/api/v1/auth/me')
    if (res.response.status === 401) {
      setCsrf('')
      return null
    }
    const s = unwrap(res)
    setCsrf(s.csrf_token)
    return s
  },
  staleTime: Infinity,
})

/** setupTOTP starts 2FA setup; the key is shown to the user once and never stored here. */
export async function setupTOTP(password: string): Promise<{ secret: string; otpauth_url: string }> {
  return unwrap(await api.POST('/api/v1/auth/2fa/setup', { body: { password } }))
}

export async function enableTOTP(code: string): Promise<void> {
  unwrap(await api.POST('/api/v1/auth/2fa/enable', { body: { code } }))
}

export async function disableTOTP(password: string, code: string): Promise<void> {
  unwrap(await api.POST('/api/v1/auth/2fa/disable', { body: { password, code } }))
}

/** changePassword sends the authenticator code too while 2FA is on; empty otherwise. */
export async function changePassword(current: string, code: string, next: string): Promise<void> {
  unwrap(await api.POST('/api/v1/auth/password', { body: { current, code, new: next } }))
}

export function useLogin() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (body: LoginBody) => unwrap(await api.POST('/api/v1/auth/login', { body })),
    onSuccess: (s) => {
      setCsrf(s.csrf_token)
      qc.setQueryData(meKey, s)
    },
  })
}
