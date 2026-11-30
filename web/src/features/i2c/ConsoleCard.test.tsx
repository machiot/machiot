import { act, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, it } from 'vitest'
import { sockets } from '@/test/fakeWs'
import { busOn, command, device, json, mockApi, session } from '@/test/mockApi'
import { renderApp } from '@/test/render'
import { parseAddr, parseHex, showBytes } from './chips'
import { outcome } from './ConsoleCard'

it('parses addresses and hex, and shows bytes and outcomes', () => {
  expect(parseAddr('3c')).toBe(60)
  expect(parseAddr(' 0x77 ')).toBe(119)
  expect(parseAddr('07')).toBeUndefined()
  expect(parseAddr('78')).toBeUndefined()
  expect(parseAddr('zz')).toBeUndefined()
  expect(parseHex(' 00 ae ')).toBe('00AE')
  expect(parseHex('')).toBe('')
  expect(parseHex('0')).toBeUndefined()
  expect(parseHex('0g')).toBeUndefined()
  expect(showBytes('41420A')).toBe('41 42 0A |AB.|')
  expect(outcome(undefined)).toBe('pending')
  expect(outcome({ id: 'c1', status: 'ok', reason: '', result: {} })).toBe('ok')
  expect(outcome({ id: 'c1', status: 'error', reason: 'nack', result: { op: 0 } })).toBe('error: nack at op 0')
  expect(outcome({ id: 'c1', status: 'rejected', reason: 'unsupported' })).toBe('rejected: unsupported')
})

function server() {
  let n = 0
  return mockApi({
    'GET /api/v1/auth/me': () => json(200, session),
    'GET /api/v1/devices/d1': () => json(200, device),
    'GET /api/v1/devices/d1/pins': () => json(200, { pins: [] }),
    'GET /api/v1/devices/d1/i2c': () => json(200, busOn),
    'GET /api/v1/devices/d1/i2c/devices': () => json(200, { devices: [] }),
    'POST /api/v1/devices/d1/commands': () => json(201, command({ id: `c${++n}`, name: 'i2c.xfer' })),
    'GET /api/v1/commands/c1': () => json(200, command({ id: 'c1', status: 'ok', result: { r: ['4142'] } })),
    'GET /api/v1/commands/c2': () => json(200, command({ id: 'c2', status: 'error', reason: 'nack', result: { op: 0 } })),
  })
}

const done = (id: string, status: string, reason = '') =>
  act(() => sockets[0].emit({ type: 'command', device_id: 'd1', data: { id, status, reason } }))

it('sends a write and a read, and keeps the history newest first', async () => {
  const calls = server()
  const user = userEvent.setup()
  renderApp('/devices/d1/i2c')
  const card = await screen.findByRole('region', { name: 'Console' })
  await user.type(within(card).getByLabelText('Write bytes (hex)'), '00 ae')
  const count = within(card).getByLabelText('Read count')
  await user.clear(count)
  await user.type(count, '2')
  await user.click(within(card).getByRole('button', { name: 'Send' }))
  const history = await within(card).findByRole('list', { name: 'History' })
  done('c1', 'ok')
  expect(await within(history).findByText('41 42 |AB|')).toBeInTheDocument()
  expect(await calls.find((r) => r.method === 'POST')!.json()).toEqual({
    name: 'i2c.xfer', args: { a: 60, ops: [{ w: '00AE' }, { r: 2 }] },
  })

  await user.clear(count)
  await user.click(within(card).getByRole('button', { name: 'Send' }))
  done('c2', 'error', 'nack')
  expect(await within(history).findByText('error: nack at op 0')).toBeInTheDocument()
  const [newest, oldest] = within(history).getAllByRole('listitem')
  expect(newest).toHaveTextContent('0x3C · write 00AE')
  expect(newest).not.toHaveTextContent('read 2')
  expect(oldest).toHaveTextContent('0x3C · write 00AE · read 2')
})

it('refuses a bad address or an empty transfer before sending', async () => {
  const calls = server()
  const user = userEvent.setup()
  renderApp('/devices/d1/i2c')
  const card = await screen.findByRole('region', { name: 'Console' })
  await user.click(within(card).getByRole('button', { name: 'Send' }))
  expect(within(card).getByText('Nothing to send: add bytes or a read count.')).toBeInTheDocument()
  const addr = within(card).getByLabelText('Address')
  await user.clear(addr)
  await user.type(addr, '7F')
  await user.type(within(card).getByLabelText('Write bytes (hex)'), '00')
  await user.click(within(card).getByRole('button', { name: 'Send' }))
  expect(within(card).getByText('Address must be hex from 08 to 77.')).toBeInTheDocument()
  expect(calls.some((r) => r.method === 'POST')).toBe(false)
})
