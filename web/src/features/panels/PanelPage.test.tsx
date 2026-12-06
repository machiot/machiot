import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, it } from 'vitest'
import { sockets } from '@/test/fakeWs'
import { renderApp } from '@/test/render'
import { json, mockApi } from '@/test/mockApi'
import { handlers, panel, server } from './test'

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

it('an unknown widget type from the server is skipped, not thrown on', async () => {
  const odd = { ...panel.doc.widgets[0], id: 'w9', type: 'hologram', title: 'Odd' }
  server('operator', { ...panel, doc: { widgets: [odd, panel.doc.widgets[0]] } })
  renderApp('/panels/p1')
  expect(await screen.findByRole('region', { name: 'Level' })).toBeInTheDocument()
  expect(screen.queryByRole('region', { name: 'Odd' })).not.toBeInTheDocument()
})

it('the sidebar sorts by position and /panels/p10 does not light up /panels/p1', async () => {
  const mk = (id: string, position: number) => ({ id, name: `P ${id}`, icon: 'sprout', position, public: false, public_controls: false })
  mockApi({ ...handlers(), 'GET /api/v1/panels': () => json(200, { panels: [mk('p10', 1), mk('p1', 0)] }) })
  renderApp('/panels/p10')
  const links = (await screen.findAllByRole('link', { name: /^P p/ })).map((a) => a.textContent)
  expect(links).toEqual(['P p1', 'P p10'])
  // p1 sorts first, so a bare startsWith match would pick it for /panels/p10.
  expect(screen.getByRole('link', { name: 'P p10' }).closest('[data-active]')).toHaveAttribute('data-active', 'true')
  expect(screen.getByRole('link', { name: 'P p1' }).closest('[data-active]')).toHaveAttribute('data-active', 'false')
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
