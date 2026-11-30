import { act, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, it } from 'vitest'
import type { Command } from '@/api/commands'
import type { Bus, I2cDevice } from '@/api/i2c'
import { sockets } from '@/test/fakeWs'
import { busOn, command, device, i2cDevice, json, mockApi, session } from '@/test/mockApi'
import { renderApp } from '@/test/render'
import { bitmap, path } from './preview'

function server({ bus = busOn, attached = [i2cDevice()], role = 'owner' }: { bus?: Bus; attached?: I2cDevice[]; role?: string } = {}) {
  let status: Command['status'] = 'pending'
  const calls = mockApi({
    'GET /api/v1/auth/me': () => json(200, { ...session, user: { ...session.user, role } }),
    'GET /api/v1/devices/d1': () => json(200, device),
    'GET /api/v1/devices/d1/pins': () => json(200, { pins: [] }),
    'GET /api/v1/devices/d1/i2c': () => json(200, bus),
    'GET /api/v1/devices/d1/i2c/devices': () => json(200, { devices: attached }),
    'POST /api/v1/devices/d1/i2c/devices/60/text': () => json(201, { commands: [command({ name: 'i2c.xfer' })] }),
    'GET /api/v1/commands/c1': () => json(200, command({ name: 'i2c.xfer', status, result: status === 'ok' ? {} : null })),
    'DELETE /api/v1/devices/d1/i2c/devices/60': () => new Response(null, { status: 204 }),
  })
  return { calls, done: () => (status = 'ok') }
}

async function card() {
  const user = userEvent.setup()
  renderApp('/devices/d1/i2c')
  return { user, card: await screen.findByRole('region', { name: 'SSD1306 0x3C' }) }
}

it('gives an LCD four lines of 20 characters and no preview', async () => {
  server({ attached: [i2cDevice({ addr: 0x27, driver: 'hd44780' })] })
  renderApp('/devices/d1/i2c')
  const c = await screen.findByRole('region', { name: 'LCD 0x27' })
  const inputs = within(c).getAllByRole('textbox')
  expect(inputs).toHaveLength(4)
  expect(inputs[0]).toHaveAttribute('maxLength', '20')
  expect(within(c).queryByRole('img', { name: 'Preview' })).not.toBeInTheDocument()
})

it('lets the viewer pick a 16×2 LCD and remembers it', async () => {
  localStorage.clear()
  const calls = mockApi({
    'GET /api/v1/auth/me': () => json(200, session),
    'GET /api/v1/devices/d1': () => json(200, device),
    'GET /api/v1/devices/d1/pins': () => json(200, { pins: [] }),
    'GET /api/v1/devices/d1/i2c': () => json(200, busOn),
    'GET /api/v1/devices/d1/i2c/devices': () => json(200, { devices: [i2cDevice({ addr: 0x27, driver: 'hd44780' })] }),
    'POST /api/v1/devices/d1/i2c/devices/39/text': () => json(201, { commands: [command({ name: 'i2c.xfer' })] }),
  })
  const user = userEvent.setup()
  renderApp('/devices/d1/i2c')
  const c = await screen.findByRole('region', { name: 'LCD 0x27' })
  await user.type(within(c).getByRole('textbox', { name: 'Line 1' }), 'abcdefghijklmnopqrst')
  await user.click(within(c).getByRole('button', { name: '16×2' }))
  const inputs = within(c).getAllByRole('textbox')
  expect(inputs).toHaveLength(2)
  expect(inputs[0]).toHaveAttribute('maxLength', '16')
  expect(inputs[0]).toHaveValue('abcdefghijklmnop')
  await user.click(within(c).getByRole('button', { name: 'Show' }))
  expect(await (await sent(calls, 'POST', '/39/text')).json()).toEqual({ lines: ['abcdefghijklmnop', ''], backlight: true })
  expect(localStorage.getItem('machiotd.lcd-size.d1.39')).toBe('16×2')
})

it('turns the LCD backlight off and keeps it off for the next text', async () => {
  localStorage.clear()
  const calls = mockApi({
    'GET /api/v1/auth/me': () => json(200, session),
    'GET /api/v1/devices/d1': () => json(200, device),
    'GET /api/v1/devices/d1/pins': () => json(200, { pins: [] }),
    'GET /api/v1/devices/d1/i2c': () => json(200, busOn),
    'GET /api/v1/devices/d1/i2c/devices': () => json(200, { devices: [i2cDevice({ addr: 0x27, driver: 'hd44780' })] }),
    'POST /api/v1/devices/d1/commands': () => json(201, command({ name: 'i2c.xfer' })),
    'POST /api/v1/devices/d1/i2c/devices/39/text': () => json(201, { commands: [command({ name: 'i2c.xfer' })] }),
    'GET /api/v1/commands/c1': () => json(200, command({ name: 'i2c.xfer', status: 'ok', result: {} })),
  })
  const user = userEvent.setup()
  renderApp('/devices/d1/i2c')
  const c = await screen.findByRole('region', { name: 'LCD 0x27' })
  const light = within(c).getByRole('checkbox', { name: 'Backlight' })
  expect(light).toBeChecked()
  await user.click(light)
  expect(await (await sent(calls, 'POST', '/commands')).json()).toEqual({ name: 'i2c.xfer', args: { a: 0x27, ops: [{ w: '00' }] } })
  act(() => sockets[0].emit({ type: 'command', device_id: 'd1', data: { id: 'c1', status: 'ok' } }))
  await user.type(within(c).getByRole('textbox', { name: 'Line 1' }), 'hi')
  await waitFor(() => expect(within(c).getByRole('button', { name: 'Show' })).toBeEnabled())
  await user.click(within(c).getByRole('button', { name: 'Show' }))
  expect(await (await sent(calls, 'POST', '/39/text')).json()).toEqual({ lines: ['hi', '', '', ''], backlight: false })
  expect(localStorage.getItem('machiotd.lcd-backlight.d1.39')).toBe('off')
})

async function sent(calls: Request[], method: string, suffix: string) {
  const find = () => calls.find((r) => r.method === method && r.url.endsWith(suffix))
  await waitFor(() => expect(find()).toBeDefined())
  return find()!
}

it('previews the lines as you type and shows them on the display', async () => {
  const s = server()
  const { user, card: c } = await card()
  await user.type(within(c).getByRole('textbox', { name: 'Line 1' }), 'Hi')
  expect(within(c).getByText('2/21')).toBeInTheDocument()
  expect(within(c).getByRole('img', { name: 'Preview' }).querySelector('path')).toHaveAttribute('d', path(bitmap(['Hi'])))

  await user.click(within(c).getByRole('button', { name: 'Show' }))
  expect(await (await sent(s.calls, 'POST', '/60/text')).json()).toEqual({ lines: ['Hi', '', '', '', '', '', '', ''] })
  expect(await within(c).findByText('Sending…')).toBeInTheDocument()
  s.done()
  act(() => sockets[0].emit({ type: 'command', device_id: 'd1', data: { id: 'c1', status: 'ok' } }))
  expect(await within(c).findByText('Sent to the display.')).toBeInTheDocument()
})

it('clears the display and detaches', async () => {
  const s = server()
  const { user, card: c } = await card()
  const line1 = within(c).getByRole('textbox', { name: 'Line 1' })
  await user.type(line1, 'Hi')
  await user.click(within(c).getByRole('button', { name: 'Clear display' }))
  expect(await (await sent(s.calls, 'POST', '/60/text')).json()).toEqual({ lines: [] })
  expect(line1).toHaveValue('')

  await user.click(within(c).getByRole('button', { name: 'Detach' }))
  await sent(s.calls, 'DELETE', '/i2c/devices/60')
})

it('gives viewers the preview and the lines read-only, with no buttons', async () => {
  server({ role: 'viewer' })
  const { card: c } = await card()
  expect(within(c).getByRole('img', { name: 'Preview' })).toBeInTheDocument()
  expect(within(c).getByRole('textbox', { name: 'Line 8' })).toHaveAttribute('readonly')
  expect(within(c).queryAllByRole('button')).toHaveLength(0)
})

it('shows one card per display and needs the bus to write', async () => {
  server({ bus: {}, attached: [i2cDevice(), i2cDevice({ addr: 61 })] })
  const { card: c } = await card()
  expect(screen.getByRole('region', { name: 'SSD1306 0x3D' })).toBeInTheDocument()
  expect(within(c).getByRole('button', { name: 'Show' })).toBeDisabled()
  expect(within(c).getByRole('button', { name: 'Clear display' })).toBeDisabled()
  expect(within(c).getByRole('button', { name: 'Detach' })).toBeEnabled()
  expect(within(c).getByText('Enable the bus to write to the display.')).toBeInTheDocument()
})
