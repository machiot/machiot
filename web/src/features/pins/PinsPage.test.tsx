import { act, screen, waitFor, within } from '@testing-library/react'
import { expect, it } from 'vitest'
import type { Pin } from '@/api/pins'
import { sockets } from '@/test/fakeWs'
import { device, json, mockApi, pin, session } from '@/test/mockApi'
import { renderApp } from '@/test/render'

function server(pins: Pin[]) {
  mockApi({
    'GET /api/v1/auth/me': () => json(200, session),
    'GET /api/v1/devices/d1': () => json(200, device),
    'GET /api/v1/devices/d1/pins': () => json(200, { pins }),
  })
  return { set: (p: Pin[]) => (pins = p) }
}

const adc = pin(34, { reported_mode: 'adc', reported_value: 2048 })

it('shows reported against desired, reserved pins, and a pending badge that clears live', async () => {
  const s = server([pin(2, { mode: 'output', value: 1, reported_mode: 'output', reported_value: 0, pending: true }), adc])
  const { router } = renderApp('/devices/d1')

  const gpio2 = await screen.findByRole('listitem', { name: /^GPIO2 / })
  expect(router.state.location.pathname).toBe('/devices/d1/pins')
  expect(screen.getByRole('heading', { name: 'Greenhouse' })).toBeInTheDocument()
  expect(within(gpio2).getByText('pending')).toBeInTheDocument()
  expect(within(gpio2).getByText('low → high')).toBeInTheDocument()
  expect(within(screen.getByRole('listitem', { name: /^GPIO34 / })).getByText('2048 / 4095 (50%)')).toBeInTheDocument()
  expect(within(screen.getByRole('listitem', { name: /^GPIO4$/ })).getByText('not configured')).toBeInTheDocument()

  const tx = screen.getByRole('listitem', { name: /^GPIO1 / })
  expect(tx).toHaveAttribute('aria-disabled', 'true')
  expect(within(screen.getByRole('region', { name: 'Reserved' })).getByRole('listitem', { name: /^GPIO1 / })).toBe(tx)
  expect(within(screen.getByRole('region', { name: 'GPIO' })).queryByRole('listitem', { name: /^GPIO1 / })).not.toBeInTheDocument()
  expect(within(tx).getByText('UART0 TX (serial console)')).toBeInTheDocument()

  s.set([pin(2, { mode: 'output', value: 1, reported_mode: 'output', reported_value: 1 }), adc])
  act(() => sockets[0].emit({ type: 'pins', device_id: 'd1' }))
  await waitFor(() => expect(within(gpio2).queryByText('pending')).not.toBeInTheDocument())
  expect(within(gpio2).getByText('high')).toBeInTheDocument()
})

it('says when the device does not exist', async () => {
  server([])
  renderApp('/devices/nope')
  expect(await screen.findByRole('alert')).toHaveTextContent('No such device.')
})

it('greys out the bus pins the server reserves', async () => {
  server([pin(21, { reserved: 'I2C bus' }), pin(22, { reserved: 'I2C bus' })])
  renderApp('/devices/d1/pins')

  const sda = await screen.findByRole('listitem', { name: 'GPIO21 (SDA)' })
  expect(sda).toHaveAttribute('aria-disabled', 'true')
  expect(within(sda).getByText('I2C bus')).toBeInTheDocument()
  expect(within(screen.getByRole('listitem', { name: 'GPIO22 (SCL)' })).getByText('I2C bus')).toBeInTheDocument()
  expect(within(screen.getByRole('listitem', { name: /^GPIO4$/ })).getByText('not configured')).toBeInTheDocument()
})

it('is read-only with a banner when the image has no pin commands', async () => {
  mockApi({
    'GET /api/v1/auth/me': () => json(200, session),
    'GET /api/v1/devices/d1': () => json(200, { ...device, caps: ['ota', 'loop', 'telem'] }),
    'GET /api/v1/devices/d1/pins': () => json(200, { pins: [pin(2, { reported_mode: 'output', reported_value: 1 })] }),
  })
  renderApp('/devices/d1/pins')
  expect(await screen.findByRole('alert')).toHaveTextContent('This firmware has no pin commands')
  expect(within(screen.getByRole('listitem', { name: /^GPIO2 / })).getByText('high')).toBeInTheDocument()
  expect(screen.queryByLabelText('Mode')).not.toBeInTheDocument()
})
