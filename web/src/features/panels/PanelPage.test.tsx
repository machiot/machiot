import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, it } from 'vitest'
import { sockets } from '@/test/fakeWs'
import { device, json, mockApi, pin, session } from '@/test/mockApi'
import { renderApp } from '@/test/render'

const panel = {
  id: 'p1', name: 'Greenhouse', icon: 'sprout', position: 0, version: 3, updated_by: 'user:u1',
  updated_at: '2026-12-05T10:00:00Z', public: false, public_controls: false,
  doc: { widgets: [{ id: 'w1', type: 'value', title: 'Level', layout: { x: 0, y: 0, w: 3, h: 2 }, targets: [{ device: 'd1', pin: 34 }] }] },
}

function server(role = 'operator', p: unknown = panel) {
  return mockApi({
    'GET /api/v1/auth/me': () => json(200, { ...session, user: { ...session.user, role } }),
    'GET /api/v1/panels': () => json(200, { panels: [{ id: 'p1', name: 'Greenhouse', icon: 'sprout', position: 0, public: false, public_controls: false }] }),
    'GET /api/v1/panels/p1': () => (p ? json(200, p) : json(404, { code: 'not_found', message: 'no such panel' })),
    'GET /api/v1/devices': () => json(200, { devices: [{ ...device, id: 'd1', name: 'Tank', online: true }] }),
    'GET /api/v1/devices/d1/pins': () => json(200, { pins: [pin(34, { reported_mode: 'input', reported_value: 7 })] }),
    'POST /api/v1/panels': () => json(201, { ...panel, id: 'p2', name: 'Pumps', doc: { widgets: [] }, version: 1 }),
  })
}

it('lists panels in the sidebar and shows the live widget', async () => {
  server()
  renderApp('/panels/p1')
  expect(await screen.findByRole('link', { name: 'Greenhouse' })).toHaveAttribute('href', '/panels/p1')
  expect(await screen.findByRole('heading', { name: 'Greenhouse' })).toBeInTheDocument()
  const w = await screen.findByRole('region', { name: 'Level' })
  expect(await within(w).findByText('7.0')).toBeInTheDocument()
})

it('follows the panel devices on the live socket', async () => {
  // Only telemetry targets need following; a pin target (the default fixture) does not.
  const w = { ...panel.doc.widgets[0], targets: [{ device: 'd1', telemetry: 'sys.net.rssi' }] }
  server('operator', { ...panel, doc: { widgets: [w] } })
  renderApp('/panels/p1')
  await screen.findByRole('region', { name: 'Level' })
  await waitFor(() => expect(sockets.at(-1)!.url).toContain('device=d1'))
  expect(sockets.at(-1)!.url).toContain('device=d1')
})

it('a panel deleted while open says so', async () => {
  server('operator', null)
  renderApp('/panels/p1')
  expect(await screen.findByText('This panel was deleted')).toBeInTheDocument()
})

it('a viewer sees no Edit and no New panel', async () => {
  server('viewer')
  renderApp('/panels/p1')
  await screen.findByRole('heading', { name: 'Greenhouse' })
  expect(screen.queryByRole('button', { name: 'Edit' })).not.toBeInTheDocument()
  expect(screen.queryByRole('button', { name: 'New panel' })).not.toBeInTheDocument()
})

it('an operator creates a panel from the sidebar', async () => {
  const calls = server()
  renderApp('/panels/p1')
  await userEvent.click(await screen.findByRole('button', { name: 'New panel' }))
  await userEvent.type(screen.getByRole('textbox', { name: 'Name' }), 'Pumps')
  await userEvent.click(screen.getByRole('button', { name: 'Create' }))
  expect(calls.some((r) => r.method === 'POST' && r.url.endsWith('/api/v1/panels'))).toBe(true)
})
