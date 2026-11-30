import { act, fireEvent, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, it } from 'vitest'
import { sockets } from '@/test/fakeWs'
import { busOn, command, device, i2cDevice, json, mockApi, session } from '@/test/mockApi'
import { renderApp } from '@/test/render'
import { readOps as eepromRead } from './at24c32'
import { readOps } from './ds3231'

const page = (r: string[]) =>
  mockApi({
    'GET /api/v1/auth/me': () => json(200, session),
    'GET /api/v1/devices/d1': () => json(200, device),
    'GET /api/v1/devices/d1/pins': () => json(200, { pins: [] }),
    'GET /api/v1/devices/d1/i2c': () => json(200, busOn),
    'GET /api/v1/devices/d1/i2c/devices': () =>
      json(200, { devices: [i2cDevice({ addr: 0x68, driver: 'ds3231' }), i2cDevice({ addr: 0x57, driver: 'at24c32' })] }),
    'POST /api/v1/devices/d1/commands': () => json(201, command({ name: 'i2c.xfer' })),
    'GET /api/v1/commands/c1': () => json(200, command({ name: 'i2c.xfer', status: 'ok', result: { r } })),
  })

it('reads the clock: time, temperature and a stopped oscillator', async () => {
  const calls = page([`08301407221126${'00'.repeat(7)}1C88001E80`])
  const user = userEvent.setup()
  renderApp('/devices/d1/i2c')
  const c = await screen.findByRole('region', { name: 'DS3231 0x68' })
  await user.click(within(c).getByRole('button', { name: 'Read' }))
  const post = calls.find((q) => q.method === 'POST' && q.url.endsWith('/commands'))!
  expect(await post.json()).toEqual({ name: 'i2c.xfer', args: readOps(0x68) })
  act(() => sockets[0].emit({ type: 'command', device_id: 'd1', data: { id: 'c1', status: 'ok' } }))
  const dl = await within(c).findByLabelText('Clock')
  expect(dl).toHaveTextContent('2026-11-22 14:30:08')
  expect(dl).toHaveTextContent('30.50 °C')
  expect(within(c).getByRole('status')).toHaveTextContent('oscillator stopped')
})

it('reads the EEPROM as rows of hex and ASCII', async () => {
  const calls = page(['4849' + 'FF'.repeat(6)])
  const user = userEvent.setup()
  renderApp('/devices/d1/i2c')
  const c = await screen.findByRole('region', { name: 'AT24C32 0x57' })
  fireEvent.change(within(c).getByLabelText('Bytes'), { target: { value: '8' } })
  await user.click(within(c).getByRole('button', { name: 'Read' }))
  const post = calls.find((q) => q.method === 'POST' && q.url.endsWith('/commands'))!
  expect(await post.json()).toEqual({ name: 'i2c.xfer', args: eepromRead(0x57, 0, 8) })
  act(() => sockets[0].emit({ type: 'command', device_id: 'd1', data: { id: 'c1', status: 'ok' } }))
  expect(await within(c).findByLabelText('Memory')).toHaveTextContent('0000 48 49 FF FF FF FF FF FF |HI......|')
})

// eeprom mocks a page with one AT24C32 whose part n is command c<n>, 512 bytes of the byte n; part nack fails at op 3.
const eeprom = (nack = -1) => {
  const parts = Object.fromEntries(
    Array.from({ length: 8 }, (_, n) => [
      `GET /api/v1/commands/c${n}`,
      () =>
        json(
          200,
          n === nack
            ? command({ id: `c${n}`, name: 'i2c.xfer', status: 'error', reason: 'nack', result: { op: 3 } })
            : command({ id: `c${n}`, name: 'i2c.xfer', status: 'ok', result: { r: Array(4).fill(`0${n}`.repeat(128)) } }),
        ),
    ]),
  )
  return mockApi({
    'GET /api/v1/auth/me': () => json(200, session),
    'GET /api/v1/devices/d1': () => json(200, device),
    'GET /api/v1/devices/d1/pins': () => json(200, { pins: [] }),
    'GET /api/v1/devices/d1/i2c': () => json(200, busOn),
    'GET /api/v1/devices/d1/i2c/devices': () => json(200, { devices: [i2cDevice({ addr: 0x57, driver: 'at24c32' })] }),
    'POST /api/v1/devices/d1/commands': async (req: Request) => {
      const { args } = (await req.json()) as { args: { ops: { w: string }[] } }
      return json(201, command({ id: `c${parseInt(args.ops[0].w, 16) / 512}`, name: 'i2c.xfer' }))
    },
    ...parts,
  })
}

const posts = (calls: Request[]) => calls.filter((q) => q.method === 'POST').length

/** startReadAll opens the page and presses Read all; parts up to last (exclusive) finish ok, one at a time. */
async function startReadAll(calls: Request[], last: number, status = 'ok') {
  const user = userEvent.setup()
  renderApp('/devices/d1/i2c')
  const c = await screen.findByRole('region', { name: 'AT24C32 0x57' })
  await user.click(within(c).getByRole('button', { name: 'Read all 4 KB' }))
  for (let n = 0; n <= last; n++) {
    // The next part goes only after the one before has finished.
    await waitFor(() => expect(posts(calls)).toBe(n + 1))
    expect(within(c).getByRole('progressbar')).toHaveAttribute('aria-valuenow', String(n))
    act(() => sockets[0].emit({ type: 'command', device_id: 'd1', data: { id: `c${n}`, status: n === last ? status : 'ok', reason: n === last && status !== 'ok' ? 'nack' : '' } }))
  }
  return c
}

it('reads the whole EEPROM one part at a time and shows it in address order', async () => {
  const c = await startReadAll(eeprom(), 7)
  const rows = (await within(c).findByLabelText('Memory')).textContent!.split('\n')
  expect(within(c).queryByRole('progressbar')).toBeNull()
  expect(rows).toHaveLength(256)
  expect(rows[0]).toMatch(/^0000 {2}00 00/)
  expect(rows[0x20]).toMatch(/^0200 {2}01 01/)
  expect(rows[255]).toMatch(/^0FF0 {2}07 07/)
})

it('stops at a part that fails and says which op', async () => {
  const calls = eeprom(2)
  const c = await startReadAll(calls, 2, 'error')
  await waitFor(() => expect(within(c).getByRole('status')).toHaveTextContent('error: nack at op 3'))
  await new Promise((r) => setTimeout(r, 300)) // well past the gap: no part 3 follows
  expect(posts(calls)).toBe(3)
  expect(within(c).getByRole('button', { name: 'Read all 4 KB' })).toBeEnabled()
})

it('refuses a write across a page boundary without sending it', async () => {
  const calls = page([])
  const user = userEvent.setup()
  renderApp('/devices/d1/i2c')
  const c = await screen.findByRole('region', { name: 'AT24C32 0x57' })
  await user.clear(within(c).getByLabelText('Address'))
  await user.type(within(c).getByLabelText('Address'), '1F')
  await user.type(within(c).getByLabelText('Data to write at the address'), 'HI')
  await user.click(within(c).getByRole('button', { name: 'Write' }))
  expect(within(c).getByRole('status')).toHaveTextContent('at most 1 bytes from 001F')
  expect(calls.some((q) => q.method === 'POST')).toBe(false)
})
