import { act, screen, waitFor } from '@testing-library/react'
import { expect, it, vi } from 'vitest'
import { sockets } from '@/test/fakeWs'
import { device, json, mockApi, session } from '@/test/mockApi'
import { renderApp } from '@/test/render'
import { liveURL } from './useLive'

/** signedIn mocks a session; set valid to false to end it. */
function signedIn(state = { valid: true }) {
  mockApi({
    'GET /api/v1/auth/me': () => (state.valid ? json(200, session) : json(401, { code: 'unauthenticated', message: 'sign in' })),
    'GET /api/v1/devices': () => json(200, { devices: [] }),
  })
  return state
}

it('opens one socket, refetches on every open and reconnects after a drop', async () => {
  signedIn()
  const { queryClient } = renderApp('/devices')
  await screen.findByRole('heading', { name: 'Devices' })
  expect(sockets).toHaveLength(1)
  expect(sockets[0].url).toMatch(/^ws:\/\/[^/]+\/api\/v1\/live$/)

  const invalidate = vi.spyOn(queryClient, 'invalidateQueries')
  act(() => sockets[0].open())
  expect(invalidate).toHaveBeenCalledWith({ queryKey: ['devices', 'o1'] })
  expect(invalidate).toHaveBeenCalledWith({ queryKey: ['ota', 'o1'] })

  act(() => sockets[0].drop(1013))
  await waitFor(() => expect(sockets).toHaveLength(2), { timeout: 2000 })
  act(() => sockets[1].open())
  expect(invalidate).toHaveBeenCalledTimes(4)
})

it('goes to login when 1008 comes and the session has ended', async () => {
  const state = signedIn()
  const { router } = renderApp('/devices')
  await screen.findByRole('heading', { name: 'Devices' })
  state.valid = false
  act(() => sockets[0].drop(1008))
  await screen.findByLabelText('Email')
  expect(router.state.location.search).toEqual({ redirect: '/devices' })
  expect(sockets).toHaveLength(1)
})

it('reconnects, not logs out, when 1008 comes but the session is still valid', async () => {
  signedIn()
  const { router } = renderApp('/devices')
  await screen.findByRole('heading', { name: 'Devices' })
  act(() => sockets[0].drop(1008))
  await waitFor(() => expect(sockets).toHaveLength(2), { timeout: 2000 })
  expect(router.state.location.pathname).toBe('/devices')
})

it('follows the device on its page and reconnects when the page changes', async () => {
  mockApi({
    'GET /api/v1/auth/me': () => json(200, session),
    'GET /api/v1/devices': () => json(200, { devices: [device] }),
    'GET /api/v1/devices/d1': () => json(200, device),
    'GET /api/v1/devices/d1/pins': () => json(200, { pins: [] }),
  })
  const { router } = renderApp('/devices/d1/pins')
  await screen.findByRole('heading', { name: 'Greenhouse' })
  expect(sockets).toHaveLength(1)
  expect(sockets[0].url).toMatch(/\/api\/v1\/live\?device=d1$/)

  await act(() => router.navigate({ to: '/devices' }))
  await screen.findByRole('heading', { name: 'Devices' })
  expect(sockets[0].closed).toBe(true)
  expect(sockets).toHaveLength(2)
  expect(sockets[1].url).toMatch(/\/api\/v1\/live$/)
})

it('liveURL repeats device and caps at 32', () => {
  expect(liveURL([])).toMatch(/\/api\/v1\/live$/)
  expect(liveURL(['a', 'b'])).toMatch(/\/api\/v1\/live\?device=a&device=b$/)
  const many = Array.from({ length: 40 }, (_, i) => `d${i}`)
  expect(new URL(liveURL(many)).searchParams.getAll('device')).toHaveLength(32)
})
