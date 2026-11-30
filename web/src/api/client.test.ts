import { expect, it } from 'vitest'
import { json, mockApi, session } from '@/test/mockApi'
import { api, ApiError, setCsrf, unwrap } from './client'

it('sends the CSRF token on writes only', async () => {
  const calls = mockApi({
    'GET /api/v1/auth/me': () => json(200, session),
    'POST /api/v1/auth/logout': () => json(204, null),
  })
  setCsrf('t1')
  unwrap(await api.GET('/api/v1/auth/me'))
  unwrap(await api.POST('/api/v1/auth/logout'))
  expect(calls.map((r) => r.headers.get('X-CSRF-Token'))).toEqual([null, 't1'])
})

it('turns an error reply into ApiError with the server code', async () => {
  mockApi({ 'GET /api/v1/auth/me': () => json(401, { code: 'unauthenticated', message: 'sign in first' }) })
  const res = await api.GET('/api/v1/auth/me')
  const err = (() => { try { unwrap(res) } catch (e) { return e } })()
  expect(err).toBeInstanceOf(ApiError)
  expect(err).toMatchObject({ status: 401, code: 'unauthenticated', message: 'sign in first' })
})
