import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, expect, it } from 'vitest'
import { sockets, stubLive } from '@/test/fakeWs'
import { json, mockApi } from '@/test/mockApi'
import { renderApp } from '@/test/render'

const value = { id: 'v', type: 'value', title: 'Level', layout: { x: 0, y: 0, w: 3, h: 2 }, targets: [{ ref: 'v.0', label: 'adc.34', kind: 'telemetry' }] }
const sw = { id: 's', type: 'switch', title: 'Pump', layout: { x: 3, y: 0, w: 3, h: 2 }, targets: [{ ref: 's.0', label: 'pin 4', kind: 'pin' }] }

beforeEach(() => stubLive())

it('shows the shared widgets with live values and no unlock prompt when nothing is locked', async () => {
  mockApi({ 'GET /api/v1/public/panels/TOK': () => json(200, { name: 'Greenhouse', locked: false, widgets: [value] }) })
  renderApp('/p/TOK')
  expect(await screen.findByRole('heading', { name: 'Greenhouse' })).toBeInTheDocument()
  expect(screen.getByRole('region', { name: 'Level' })).toBeInTheDocument()
  expect(screen.queryByRole('button', { name: 'Unlock' })).not.toBeInTheDocument()
  await waitFor(() => expect(sockets).toHaveLength(1))
  expect(sockets[0].url).toBe(`ws://${location.host}/api/v1/public/panels/TOK/live`)
  sockets[0].open()
  sockets[0].emit({ values: { 'v.0': { v: 5, online: true } } })
  expect(await screen.findByText('5.0')).toBeInTheDocument()
})

it('unlocks with the password and shows the server message on a wrong one', async () => {
  let open = false
  const calls = mockApi({
    'GET /api/v1/public/panels/TOK': () => json(200, open ? { name: 'G', locked: false, widgets: [value, sw] } : { name: 'G', locked: true, widgets: [value] }),
    'POST /api/v1/public/panels/TOK/unlock': async (req) => {
      if (((await req.json()) as { password: string }).password !== 'correct horse battery') return json(401, { code: 'wrong_password', message: 'Wrong password' })
      open = true
      return json(204, null)
    },
  })
  const user = userEvent.setup()
  renderApp('/p/TOK')
  const field = await screen.findByLabelText('Some widgets need the password')
  expect(screen.queryByRole('region', { name: 'Pump' })).not.toBeInTheDocument()
  await user.type(field, 'nope')
  await user.click(screen.getByRole('button', { name: 'Unlock' }))
  expect(await screen.findByRole('alert')).toHaveTextContent('Wrong password')
  await user.clear(field)
  await user.type(field, 'correct horse battery')
  await user.click(screen.getByRole('button', { name: 'Unlock' }))
  expect(await screen.findByRole('region', { name: 'Pump' })).toBeInTheDocument()
  expect(screen.queryByLabelText('Some widgets need the password')).not.toBeInTheDocument()
  expect(calls.filter((r) => r.method === 'POST')).toHaveLength(2)
  await waitFor(() => expect(sockets).toHaveLength(2)) // reconnected with the cookie
})

it('sends a switch through the act endpoint', async () => {
  const calls = mockApi({
    'GET /api/v1/public/panels/TOK': () => json(200, { name: 'G', locked: false, widgets: [sw] }),
    'POST /api/v1/public/panels/TOK/widgets/s/act': () => json(200, { failed: [{ ref: 's.0', message: 'pin 4 is not set to output' }] }),
  })
  const user = userEvent.setup()
  renderApp('/p/TOK')
  await user.click(await screen.findByRole('switch', { name: 'Pump' }))
  expect(await screen.findByRole('alert')).toHaveTextContent('pin 4: pin 4 is not set to output')
  expect(await calls.find((r) => r.url.endsWith('/widgets/s/act'))!.json()).toEqual({ value: 1 })
})

it('flips the page to gone when an act answers 404', async () => {
  let gone = false
  mockApi({
    'GET /api/v1/public/panels/TOK': () => (gone ? json(404, { code: 'link_gone', message: 'This link no longer works' }) : json(200, { name: 'G', locked: false, widgets: [sw] })),
    'POST /api/v1/public/panels/TOK/widgets/s/act': () => {
      gone = true
      return json(404, { code: 'not_found', message: 'no such control on this link' })
    },
  })
  const user = userEvent.setup()
  renderApp('/p/TOK')
  await user.click(await screen.findByRole('switch', { name: 'Pump' }))
  expect(await screen.findByText('This link no longer works')).toBeInTheDocument()
})

it('disables the switch while its act is in flight', async () => {
  let finish!: () => void
  const held = new Promise<void>((r) => (finish = r))
  mockApi({
    'GET /api/v1/public/panels/TOK': () => json(200, { name: 'G', locked: false, widgets: [sw] }),
    'POST /api/v1/public/panels/TOK/widgets/s/act': async () => {
      await held
      return json(200, { failed: [] })
    },
  })
  const user = userEvent.setup()
  renderApp('/p/TOK')
  const toggle = await screen.findByRole('switch', { name: 'Pump' })
  await user.click(toggle)
  await waitFor(() => expect(toggle).toHaveAttribute('aria-disabled', 'true'))
  finish()
  await waitFor(() => expect(toggle).not.toHaveAttribute('aria-disabled', 'true'))
})

it('ignores a live frame that is not JSON', async () => {
  mockApi({ 'GET /api/v1/public/panels/TOK': () => json(200, { name: 'G', locked: false, widgets: [value] }) })
  renderApp('/p/TOK')
  await waitFor(() => expect(sockets).toHaveLength(1))
  sockets[0].open()
  sockets[0].onmessage?.({ data: 'not json' } as MessageEvent)
  sockets[0].emit({ values: { 'v.0': { v: 7, online: true } } })
  expect(await screen.findByText('7.0')).toBeInTheDocument()
})

it('says the link no longer works on 404, and after the socket closes with 1008', async () => {
  let gone = false
  mockApi({
    'GET /api/v1/public/panels/TOK': () => (gone ? json(404, { code: 'link_gone', message: 'This link no longer works' }) : json(200, { name: 'G', locked: false, widgets: [value] })),
  })
  renderApp('/p/TOK')
  await screen.findByRole('heading', { name: 'G' })
  await waitFor(() => expect(sockets).toHaveLength(1))
  gone = true
  sockets[0].drop(1008)
  expect(await screen.findByText('This link no longer works')).toBeInTheDocument()
})
