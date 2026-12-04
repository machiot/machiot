import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, it } from 'vitest'
import type { Role } from '@/api/auth'
import { json, mockApi, session } from '@/test/mockApi'
import { renderApp } from '@/test/render'

function server(role: Role) {
  return mockApi({
    'GET /api/v1/auth/me': () => json(200, { ...session, user: { ...session.user, role } }),
    'GET /api/v1/devices': () => json(200, { devices: [] }),
    'GET /api/v1/device-setup': () => json(200, { server_url: 'https://192.168.1.5:8443', ca: '' }),
    'GET /api/v1/wifi-networks': () => json(200, { networks: ['Home Net'] }),
    'POST /api/v1/provisioning-tokens': () => json(201, { token: 'test-token_0001', expires_at: '2026-01-01T11:15:00Z' }),
  })
}

it('creates a one-time token for a board and shows how to connect', async () => {
  const calls = server('admin')
  const { router } = renderApp('/devices/new')
  const user = userEvent.setup()

  await user.selectOptions(await screen.findByLabelText('Board'), 'esp8266-nodemcu')
  await user.type(screen.getByLabelText('Name'), 'Garage')
  await user.click(screen.getByRole('button', { name: 'Create token' }))

  expect(await screen.findByText('test-token_0001')).toBeInTheDocument()
  const post = calls.find((r) => r.method === 'POST')!
  expect(post.headers.get('X-CSRF-Token')).toBe('csrf-1')
  expect(await post.json()).toEqual({ board: 'esp8266-nodemcu', name: 'Garage' })
  expect(screen.getByRole('img', { name: 'QR code of the token' }).innerHTML).toContain('<svg')
  expect(screen.getByText(/machiot-setup-/)).toBeInTheDocument()
  expect(screen.getByText(/machiotsim --server https:\/\/192\.168\.1\.5:8443 --token test-token_0001 --board esp8266-nodemcu/)).toBeInTheDocument()

  await user.click(screen.getByRole('button', { name: 'Done' }))
  await waitFor(() => expect(router.state.location.pathname).toBe('/devices'))
})

it('is for admins only', async () => {
  server('operator')
  renderApp('/devices/new')
  expect(await screen.findByRole('alert')).toHaveTextContent('Only admins can add devices.')
})
