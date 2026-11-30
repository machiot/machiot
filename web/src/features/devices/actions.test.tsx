import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it, vi } from 'vitest'
import type { Role } from '@/api/auth'
import type { Device } from '@/api/devices'
import { command, device, json, mockApi, session } from '@/test/mockApi'
import { renderApp } from '@/test/render'

afterEach(() => vi.restoreAllMocks())

const devices: Device[] = [
  device,
  { ...device, id: 'd2', name: 'Garage' },
  { ...device, id: 'd3', name: 'Old', status: 'revoked', online: false },
]
const me = (role: Role) => () => json(200, { ...session, user: { ...session.user, role } })
const posts = async (calls: Request[]) =>
  Promise.all(calls.filter((r) => r.method === 'POST').map((r) => r.clone().json()))

it('reboots and revokes the selected devices after confirming', async () => {
  const calls = mockApi({
    'GET /api/v1/auth/me': me('owner'),
    'GET /api/v1/devices': () => json(200, { devices }),
    'POST /api/v1/devices/d1/commands': () => json(201, command({ name: 'reboot' })),
    'POST /api/v1/devices/d2/commands': () => json(201, command({ id: 'c2', device_id: 'd2', name: 'reboot' })),
    'DELETE /api/v1/devices/d1': () => json(204, null),
    // DELETE d2 has no mock, so it answers 404.
  })
  const confirm = vi.spyOn(window, 'confirm').mockReturnValue(true)
  renderApp('/devices')
  const user = userEvent.setup()

  await user.click(await screen.findByLabelText('Select all shown'))
  expect(screen.getByText('2 selected')).toBeInTheDocument() // "Old" is revoked
  await user.click(screen.getByRole('button', { name: 'Reboot' }))
  expect(confirm).toHaveBeenCalledWith('Reboot 2 devices?')
  expect(await screen.findByText('Reboot: done for 2.')).toBeInTheDocument()
  expect(await posts(calls)).toEqual([{ name: 'reboot' }, { name: 'reboot' }])
  expect(screen.getByText('0 selected')).toBeInTheDocument()

  await user.click(screen.getByLabelText('Select Greenhouse'))
  await user.click(screen.getByLabelText('Select Garage'))
  await user.click(screen.getByRole('button', { name: 'Revoke' }))
  expect(await screen.findByText('Revoke: 1 of 2 failed.')).toBeInTheDocument()
  expect(calls.filter((r) => r.method !== 'GET').map((r) => r.headers.get('X-CSRF-Token'))).toEqual(Array(4).fill('csrf-1'))
})

it('an operator reboots one device only after confirming; a viewer cannot', async () => {
  const calls = mockApi({
    'GET /api/v1/auth/me': me('operator'),
    'GET /api/v1/devices/d1': () => json(200, device),
    'GET /api/v1/devices/d1/pins': () => json(200, { pins: [] }),
    'POST /api/v1/devices/d1/commands': () => json(201, command({ name: 'reboot' })),
  })
  vi.spyOn(window, 'confirm').mockReturnValueOnce(false).mockReturnValueOnce(true)
  renderApp('/devices/d1/pins')
  const user = userEvent.setup()
  const reboot = await screen.findByRole('button', { name: 'Reboot' })
  await user.click(reboot)
  await user.click(reboot)
  await waitFor(async () => expect(await posts(calls)).toEqual([{ name: 'reboot' }]))
})

it('a viewer gets no selection and no reboot', async () => {
  mockApi({ 'GET /api/v1/auth/me': me('viewer'), 'GET /api/v1/devices': () => json(200, { devices }) })
  renderApp('/devices')
  expect(await screen.findByRole('link', { name: 'Garage' })).toBeInTheDocument()
  expect(screen.queryByRole('checkbox')).not.toBeInTheDocument()
  expect(screen.queryByRole('button', { name: 'Reboot' })).not.toBeInTheDocument()
})
