import { act, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, it } from 'vitest'
import type { Bus, I2cDevice } from '@/api/i2c'
import { sockets } from '@/test/fakeWs'
import { busOn, command, device, i2cDevice, json, mockApi, session } from '@/test/mockApi'
import { renderApp } from '@/test/render'
import { chipsAt } from './chips'

function server(found: number[], { bus = busOn as Bus, attached = [] as I2cDevice[] } = {}) {
  return mockApi({
    'GET /api/v1/auth/me': () => json(200, session),
    'GET /api/v1/devices/d1': () => json(200, device),
    'GET /api/v1/devices/d1/pins': () => json(200, { pins: [] }),
    'GET /api/v1/devices/d1/i2c': () => json(200, bus),
    'GET /api/v1/devices/d1/i2c/devices': () => json(200, { devices: attached }),
    'POST /api/v1/devices/d1/commands': () => json(201, command({ name: 'i2c.scan' })),
    'GET /api/v1/commands/c1': () => json(200, command({ name: 'i2c.scan', status: 'ok', result: { found } })),
    'POST /api/v1/devices/d1/i2c/devices': async (req) => json(201, i2cDevice({ addr: (await req.json()).addr })),
  })
}

async function scan() {
  const user = userEvent.setup()
  renderApp('/devices/d1/i2c')
  const card = await screen.findByRole('region', { name: 'Scan' })
  await user.click(within(card).getByRole('button', { name: 'Scan' }))
  act(() => sockets[0].emit({ type: 'command', device_id: 'd1', data: { id: 'c1', status: 'ok' } }))
  return { user, card }
}

it('knows the likely chips of an address', () => {
  expect(chipsAt(0x3c)).toEqual(['SSD1306'])
  expect(chipsAt(0x23)).toEqual(['PCF8574/MCP23017', 'BH1750'])
  expect(chipsAt(0x30)).toEqual([])
})

it('lists found addresses with likely chips and attaches an SSD1306', async () => {
  const calls = server([60, 118])
  const { user, card } = await scan()
  const oled = await within(card).findByRole('listitem', { name: '0x3C' })
  expect(oled).toHaveTextContent('SSD1306')
  const bme = within(card).getByRole('listitem', { name: '0x76' })
  expect(bme).toHaveTextContent('BME280/BMP280')
  expect(within(bme).queryByRole('button')).not.toBeInTheDocument()

  await user.click(within(oled).getByRole('button', { name: 'Attach as SSD1306' }))
  await waitFor(() => expect(calls.some((r) => r.url.endsWith('/i2c/devices') && r.method === 'POST')).toBe(true))
  const req = calls.find((r) => r.url.endsWith('/i2c/devices') && r.method === 'POST')!
  expect(await req.json()).toEqual({ addr: 60, driver: 'ssd1306' })
})

it('attaches a PCF8574 backpack as an LCD', async () => {
  const calls = server([0x27])
  const { user, card } = await scan()
  const lcd = await within(card).findByRole('listitem', { name: '0x27' })
  await user.click(within(lcd).getByRole('button', { name: 'Attach as LCD' }))
  await waitFor(() => expect(calls.some((r) => r.url.endsWith('/i2c/devices') && r.method === 'POST')).toBe(true))
  const req = calls.find((r) => r.url.endsWith('/i2c/devices') && r.method === 'POST')!
  expect(await req.json()).toEqual({ addr: 0x27, driver: 'hd44780' })
})

it('says when nothing answered', async () => {
  server([])
  const { card } = await scan()
  expect(await within(card).findByText('No device answered: check wiring, power and pull-ups.')).toBeInTheDocument()
})

it('offers no attach for an address already attached', async () => {
  server([60], { attached: [i2cDevice()] })
  const { card } = await scan()
  const oled = await within(card).findByRole('listitem', { name: '0x3C' })
  expect(within(oled).queryByRole('button')).not.toBeInTheDocument()
})

it('cannot scan while the bus is off', async () => {
  server([], { bus: {} })
  renderApp('/devices/d1/i2c')
  const card = await screen.findByRole('region', { name: 'Scan' })
  expect(within(card).getByRole('button', { name: 'Scan' })).toBeDisabled()
})
