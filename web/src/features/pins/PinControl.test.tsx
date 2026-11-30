import { act, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, it } from 'vitest'
import type { Role } from '@/api/auth'
import { sockets } from '@/test/fakeWs'
import { command, device, json, mockApi, pin, session } from '@/test/mockApi'
import { renderApp } from '@/test/render'

function server(role: Role) {
  return mockApi({
    'GET /api/v1/auth/me': () => json(200, { ...session, user: { ...session.user, role } }),
    'GET /api/v1/devices/d1': () => json(200, device),
    // The server's view never changes here: a rejected write was rolled back (Task 1).
    'GET /api/v1/devices/d1/pins': () =>
      json(200, { pins: [pin(2, { mode: 'output', value: 0, reported_mode: 'output', reported_value: 0 })] }),
    'POST /api/v1/devices/d1/commands': () => json(201, command()),
  })
}
// clone(): mockApi keeps clones and each body can be read once, so re-reading must not consume it.
const posts = (calls: Request[]) => Promise.all(calls.filter((r) => r.method === 'POST').map((r) => r.clone().json()))

it('an operator toggles an output; a rejection rolls back and shows the reason', async () => {
  const calls = server('operator')
  renderApp('/devices/d1/pins')
  const user = userEvent.setup()
  const gpio2 = await screen.findByRole('listitem', { name: /^GPIO2 / })

  await user.click(within(gpio2).getByRole('button', { name: 'Turn on' }))
  expect(await within(gpio2).findByText('pending')).toBeInTheDocument()
  expect(within(gpio2).getByText('low → high')).toBeInTheDocument()
  expect(within(gpio2).getByRole('button', { name: 'Turn off' })).toBeInTheDocument()
  await waitFor(async () => expect(await posts(calls)).toEqual([{ name: 'pin.write', args: { p: 2, v: 1 } }]))

  act(() => {
    sockets[0].emit({ type: 'command', device_id: 'd1', data: { id: 'c1', status: 'rejected', reason: 'busy' } })
    sockets[0].emit({ type: 'pins', device_id: 'd1' })
  })
  expect(await within(gpio2).findByText('rejected: busy')).toBeInTheDocument()
  await waitFor(() => expect(within(gpio2).queryByText('pending')).not.toBeInTheDocument())
  expect(within(gpio2).getByRole('button', { name: 'Turn on' })).toBeInTheDocument()

  const gpio4 = screen.getByRole('listitem', { name: /^GPIO4$/ })
  await user.selectOptions(within(gpio4).getByLabelText('Mode'), 'pwm')
  await waitFor(async () => expect((await posts(calls))[1]).toEqual({ name: 'pin.mode', args: { p: 4, m: 'pwm' } }))
})

it('a PWM slider follows the server when the pins change', async () => {
  let duty = 300
  mockApi({
    'GET /api/v1/auth/me': () => json(200, session),
    'GET /api/v1/devices/d1': () => json(200, device),
    'GET /api/v1/devices/d1/pins': () =>
      json(200, { pins: [pin(4, { mode: 'pwm', value: duty, reported_mode: 'pwm', reported_value: duty })] }),
  })
  renderApp('/devices/d1/pins')
  const gpio4 = await screen.findByRole('listitem', { name: /^GPIO4$/ })
  expect(within(gpio4).getByLabelText('Duty')).toHaveValue('300')

  duty = 500
  act(() => sockets[0].emit({ type: 'pins', device_id: 'd1' }))
  await waitFor(() => expect(within(gpio4).getByLabelText('Duty')).toHaveValue('500'))
})

it('an operator reads an input; the reported level shows after the pins event', async () => {
  let level = 0
  const calls = mockApi({
    'GET /api/v1/auth/me': () => json(200, { ...session, user: { ...session.user, role: 'operator' } }),
    'GET /api/v1/devices/d1': () => json(200, device),
    'GET /api/v1/devices/d1/pins': () =>
      json(200, { pins: [pin(5, { mode: 'input_pullup', value: null, reported_mode: 'input_pullup', reported_value: level })] }),
    'POST /api/v1/devices/d1/commands': () => json(201, command()),
  })
  renderApp('/devices/d1/pins')
  const user = userEvent.setup()
  const gpio5 = await screen.findByRole('listitem', { name: /^GPIO5/ })
  expect(within(gpio5).getByText('low')).toBeInTheDocument()

  await user.click(within(gpio5).getByRole('button', { name: 'Read' }))
  await waitFor(async () => expect(await posts(calls)).toEqual([{ name: 'pin.read', args: { p: 5 } }]))

  level = 1
  act(() => sockets[0].emit({ type: 'pins', device_id: 'd1' }))
  expect(await within(gpio5).findByText('high')).toBeInTheDocument()
})

it('a viewer gets no controls', async () => {
  server('viewer')
  renderApp('/devices/d1/pins')
  const gpio2 = await screen.findByRole('listitem', { name: /^GPIO2 / })
  expect(within(gpio2).queryByRole('button')).not.toBeInTheDocument()
  expect(within(gpio2).queryByLabelText('Mode')).not.toBeInTheDocument()
})
