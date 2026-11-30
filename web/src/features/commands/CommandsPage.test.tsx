import { act, screen, within } from '@testing-library/react'
import { expect, it } from 'vitest'
import { sockets } from '@/test/fakeWs'
import { command, device, json, mockApi, session } from '@/test/mockApi'
import { renderApp } from '@/test/render'

it('lists the device’s commands, links rollouts and refetches on a command event', async () => {
  let list = [
    command({ id: 'c2', name: 'reboot', status: 'rejected', reason: 'busy', created_by: 'rollout:r1' }),
    command({ id: 'c1', name: 'ping', status: 'ok', created_by: 'user:u1' }),
  ]
  mockApi({
    'GET /api/v1/auth/me': () => json(200, session),
    'GET /api/v1/devices/d1': () => json(200, device),
    'GET /api/v1/devices/d1/commands': () => json(200, { commands: list }),
  })
  renderApp('/devices/d1/commands')

  const table = await screen.findByRole('table', { name: 'Commands' })
  const rows = within(table).getAllByRole('row')
  expect(rows).toHaveLength(3)
  expect(within(rows[1]).getByText('rejected: busy')).toBeInTheDocument()
  expect(within(rows[1]).getByRole('link', { name: 'Rollout r1' })).toHaveAttribute('href', '/ota/rollouts/r1')
  expect(within(rows[2]).getByText('user:u1')).toBeInTheDocument()
  expect(screen.getByRole('link', { name: 'Commands' })).toHaveAttribute('aria-current', 'page')

  list = [command({ id: 'c3', name: 'pin.write', status: 'pending' }), ...list]
  act(() => sockets[0].emit({ type: 'command', device_id: 'd1', data: { id: 'c3', status: 'pending' } }))
  expect(await within(table).findByText('pin.write')).toBeInTheDocument()
})
