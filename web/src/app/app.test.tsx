import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, it } from 'vitest'
import { ApiError } from '@/api/client'
import { json, mockApi, session } from '@/test/mockApi'
import { renderApp } from '@/test/render'

function fakeServer() {
  let signedIn = false
  const calls = mockApi({
    'GET /api/v1/auth/me': () => (signedIn ? json(200, session) : json(401, { code: 'unauthenticated', message: 'sign in' })),
    'POST /api/v1/auth/login': () => ((signedIn = true), json(200, session)),
    'POST /api/v1/auth/logout': () => ((signedIn = false), json(204, null)),
    'GET /api/v1/devices': () => json(200, { devices: [] }),
  })
  return { calls, signIn: () => (signedIn = true) }
}

async function signIn() {
  const user = userEvent.setup()
  await user.type(await screen.findByLabelText('Email'), 'you@example.com')
  await user.type(screen.getByLabelText('Password'), 'pw')
  await user.click(screen.getByRole('button', { name: 'Sign in' }))
  return user
}

it('sends a signed-out visitor to login and back, and signs out', async () => {
  const { calls } = fakeServer()
  const { router } = renderApp('/devices')
  await screen.findByLabelText('Email')
  expect(router.state.location.search).toEqual({ redirect: '/devices' })
  const user = await signIn()
  expect(await screen.findByRole('heading', { name: 'Devices' })).toBeInTheDocument()
  expect(screen.getByText('you@example.com')).toBeInTheDocument()

  await user.click(screen.getByRole('button', { name: 'Sign out' }))
  await screen.findByLabelText('Email')
  const logout = calls.find((r) => r.method === 'POST' && r.url.endsWith('/api/v1/auth/logout'))
  expect(logout?.headers.get('X-CSRF-Token')).toBe('csrf-1')
})

it.each(['//evil.example/x', '/\t/evil.example'])('ignores a redirect to another origin (%j)', async (redirect) => {
  fakeServer()
  const { router } = renderApp(`/login?redirect=${encodeURIComponent(redirect)}`)
  await signIn()
  await screen.findByRole('heading', { name: 'Devices' })
  expect(router.state.location.pathname).toBe('/devices')
})

it('sends a signed-in visitor on /login to the app', async () => {
  fakeServer().signIn()
  renderApp('/login')
  expect(await screen.findByRole('heading', { name: 'Devices' })).toBeInTheDocument()
})

it('goes to login when any request answers 401', async () => {
  fakeServer().signIn()
  const { queryClient, router } = renderApp('/')
  await screen.findByRole('heading', { name: 'Devices' })
  await queryClient
    .fetchQuery({ queryKey: ['x'], queryFn: () => Promise.reject(new ApiError(401, 'unauthenticated', 'expired')) })
    .catch(() => {})
  await screen.findByLabelText('Email')
  expect(router.state.location.search).toEqual({ redirect: '/devices' })
})

it('does not send a visitor on a public panel page to login on a 401', async () => {
  mockApi({ 'GET /api/v1/public/panels/TOK': () => json(200, { name: 'Greenhouse', locked: false, widgets: [] }) })
  const { queryClient, router } = renderApp('/p/TOK')
  await screen.findByRole('heading', { name: 'Greenhouse' })
  await queryClient
    .fetchQuery({ queryKey: ['y'], queryFn: () => Promise.reject(new ApiError(401, 'wrong_password', 'Wrong password')) })
    .catch(() => {})
  expect(router.state.location.pathname).toBe('/p/TOK')
})
