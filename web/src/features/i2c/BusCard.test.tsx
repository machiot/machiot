import { screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, it } from 'vitest'
import type { Bus } from '@/api/i2c'
import { busOn, device, json, mockApi, session } from '@/test/mockApi'
import { renderApp } from '@/test/render'

type Handler = (req: Request) => Response | Promise<Response>

function server({ bus = {} as Bus, put = (() => json(200, bus)) as Handler, board = device.board, role = 'owner' } = {}) {
  return mockApi({
    'GET /api/v1/auth/me': () => json(200, { ...session, user: { ...session.user, role } }),
    'GET /api/v1/devices/d1': () => json(200, { ...device, board }),
    'GET /api/v1/devices/d1/pins': () => json(200, { pins: [] }),
    'GET /api/v1/devices/d1/i2c': () => json(200, bus),
    'GET /api/v1/devices/d1/i2c/devices': () => json(200, { devices: [] }),
    'PUT /api/v1/devices/d1/i2c': put,
    'DELETE /api/v1/devices/d1/i2c': () => json(200, { reported: busOn.reported, pending: true }),
  })
}

const card = () => screen.findByRole('region', { name: 'Bus' })

it('enables the bus with the chosen pair and speed, then shows it pending', async () => {
  const calls = server({ put: async (req) => json(200, { desired: await req.json(), pending: true }) })
  const user = userEvent.setup()
  renderApp('/devices/d1/i2c')
  const bus = await card()
  expect(screen.getByRole('link', { name: 'I2C' })).toBeInTheDocument()
  expect(within(bus).getByText('Off')).toBeInTheDocument()
  expect(screen.getByText('No chips attached.')).toBeInTheDocument()
  expect(within(bus).getByRole('combobox', { name: 'Pins' })).toHaveDisplayValue('SDA 21 / SCL 22')

  await user.click(within(bus).getByRole('button', { name: '400 kHz' }))
  await user.click(within(bus).getByRole('button', { name: 'Enable' }))
  expect(await within(bus).findByText('SDA 21 / SCL 22 · 400 kHz')).toBeInTheDocument()
  expect(within(bus).getByText('pending')).toBeInTheDocument()
  expect(await calls.find((r) => r.method === 'PUT')!.json()).toEqual({ sda: 21, scl: 22, hz: 400000 })
})

it("shows the server's message when the bus is refused", async () => {
  server({ put: () => json(422, { code: 'invalid_bus', message: 'invalid I2C bus: pin 21 is an output' }) })
  const user = userEvent.setup()
  renderApp('/devices/d1/i2c')
  await user.click(within(await card()).getByRole('button', { name: 'Enable' }))
  expect(await screen.findByText('invalid I2C bus: pin 21 is an output')).toBeInTheDocument()
})

it("shows the device's refusal and disables the bus", async () => {
  const calls = server({ bus: { desired: busOn.desired, reported: { ...busOn.reported!, err: 'bus_error' } } })
  const user = userEvent.setup()
  renderApp('/devices/d1/i2c')
  const bus = await card()
  expect(within(bus).getByText('The device refused the bus: bus_error')).toBeInTheDocument()

  await user.click(within(bus).getByRole('button', { name: 'Disable' }))
  expect(await within(bus).findByText('Off')).toBeInTheDocument()
  expect(within(bus).getByText('pending')).toBeInTheDocument()
  expect(calls.some((r) => r.method === 'DELETE')).toBe(true)
})

it('shows a viewer the bus without controls', async () => {
  server({ bus: busOn, role: 'viewer' })
  renderApp('/devices/d1/i2c')
  const bus = await card()
  expect(within(bus).getByText('SDA 21 / SCL 22 · 100 kHz')).toBeInTheDocument()
  expect(within(bus).queryByRole('button')).not.toBeInTheDocument()
})

it('has no I2C tab on a board without the i2c cap', async () => {
  server({ board: 'no-such-board' })
  renderApp('/devices/d1/pins')
  expect(await screen.findByRole('link', { name: 'Pins' })).toBeInTheDocument()
  expect(screen.queryByRole('link', { name: 'I2C' })).not.toBeInTheDocument()
})
