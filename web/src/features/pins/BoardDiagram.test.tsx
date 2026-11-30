import { cleanup, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, expect, it } from 'vitest'
import { boardOf } from '@/api/boards'
import { device, json, mockApi, pin, session } from '@/test/mockApi'
import { renderApp } from '@/test/render'
import { kind } from './BoardDiagram'
import { layouts } from './layouts'

beforeEach(() => localStorage.clear())

it('maps every header GPIO to a pin of its profile, once', () => {
  for (const [id, variants] of Object.entries(layouts)) {
    const pins = new Set(boardOf(id)!.pins.map((p) => p.p))
    for (const v of variants) {
      const gpios = [...v.left, ...v.right].flatMap((h) => (h.p === undefined ? [] : [h.p]))
      expect(gpios.filter((p) => !pins.has(p)), `${id}/${v.id}`).toEqual([])
      expect(new Set(gpios).size, `${id}/${v.id}`).toBe(gpios.length)
    }
  }
  const [c38, c30] = layouts['esp32-devkit']
  expect([c38.left.length, c38.right.length, c30.left.length, c30.right.length]).toEqual([19, 19, 15, 15])
})

it('colours a pin by its reported state', () => {
  const row = (state?: Parameters<typeof pin>[1], reserved?: string) => ({ p: 4, label: 'GPIO4', reserved, state: state && pin(4, state) })
  expect(kind({ name: 'GND' }, undefined)).toBe('power')
  expect(kind({ name: 'TX', p: 1 }, row(undefined, 'UART0 TX'))).toBe('reserved')
  expect(kind({ name: '4', p: 4 }, row())).toBe('unset')
  expect(kind({ name: '4', p: 4 }, row({ reported_mode: 'output', reported_value: 1 }))).toBe('high')
  expect(kind({ name: '4', p: 4 }, row({ reported_mode: 'output', reported_value: 0 }))).toBe('low')
  expect(kind({ name: '4', p: 4 }, row({ reported_mode: 'input_pullup', reported_value: 0 }))).toBe('input')
  expect(kind({ name: '4', p: 4 }, row({ reported_mode: 'pwm', reported_value: 500 }))).toBe('pwm')
  expect(kind({ name: '4', p: 4 }, row({ reported_mode: 'adc', reported_value: 9 }))).toBe('adc')
})

function server(board = device.board) {
  mockApi({
    'GET /api/v1/auth/me': () => json(200, session),
    'GET /api/v1/devices/d1': () => json(200, { ...device, board }),
    'GET /api/v1/devices/d1/pins': () => json(200, { pins: [pin(2, { reported_mode: 'output', reported_value: 1 })] }),
  })
}

it('switches between 30 and 38 pins, remembers it, and selects a card on click', async () => {
  server()
  const user = userEvent.setup()
  renderApp('/devices/d1/pins')
  const art = await screen.findByRole('group', { name: /38 pins/ })
  expect(within(art).getByRole('button', { name: /^2 · GPIO2 .*output: high/ })).toBeInTheDocument()
  expect(within(art).getByRole('img', { name: /^TX · GPIO1 .*UART0 TX/ })).toBeInTheDocument()

  await user.click(within(art).getByRole('button', { name: /^2 · / }))
  expect(screen.getByRole('listitem', { name: /^GPIO2 / })).toHaveAttribute('aria-current', 'true')

  await user.click(screen.getByRole('button', { name: '30 pins (DevKit V1)' }))
  const art30 = screen.getByRole('group', { name: /30 pins/ })
  expect(within(art30).getByRole('button', { name: /^D2 · GPIO2 / })).toHaveAttribute('aria-pressed', 'true')
  cleanup()

  renderApp('/devices/d1/pins')
  expect(await screen.findByRole('group', { name: /30 pins/ })).toBeInTheDocument()
})

it('shows no diagram for a board without a layout', async () => {
  server('no-such-board')
  renderApp('/devices/d1/pins')
  expect(await screen.findByRole('listitem', { name: 'Pin 2' })).toBeInTheDocument()
  expect(screen.queryByRole('group', { name: /pins/ })).not.toBeInTheDocument()
})
