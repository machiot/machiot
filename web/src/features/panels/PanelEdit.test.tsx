import { act, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, it } from 'vitest'
import { json, mockApi, pin } from '@/test/mockApi'
import { answer, renderApp } from '@/test/render'
import { handlers, panel } from './test'

const conflicting = (theirs: unknown) => ({
  ...handlers('operator'),
  'GET /api/v1/panels/p1': () => json(200, theirs),
  'PUT /api/v1/panels/p1': async (req: Request) => {
    const b = await req.clone().json()
    if (!b.force) return json(409, { code: 'version_conflict', message: 'changed', details: { version: 4 } })
    return json(200, { ...panel, version: 5, doc: b.doc, name: b.name })
  },
})
const theirs = { ...panel, version: 4, doc: { widgets: [{ id: 'w1', type: 'text', title: 'Theirs', layout: { x: 0, y: 0, w: 4, h: 2 }, targets: [] }] } }

async function conflict(user: ReturnType<typeof userEvent.setup>) {
  await user.click(await screen.findByRole('button', { name: 'Edit' }))
  await user.click(screen.getByRole('button', { name: 'Add widget' }))
  await user.click(screen.getByRole('button', { name: 'Text' }))
  await user.click(screen.getByRole('button', { name: 'Save' }))
  return screen.findByText('Someone else saved this panel')
}

it('a save conflict keeps the draft; Overwrite sends force', async () => {
  const calls = mockApi(conflicting(panel))
  renderApp('/panels/p1')
  const user = userEvent.setup()
  await conflict(user)
  expect(screen.getByRole('region', { name: 'Text' })).toBeInTheDocument()
  await user.click(screen.getByRole('button', { name: 'Overwrite' }))
  await waitFor(() => expect(screen.queryByRole('button', { name: 'Save' })).not.toBeInTheDocument())
  const puts = await Promise.all(calls.filter((r) => r.method === 'PUT').map((r) => r.clone().json()))
  expect(puts.at(-1)).toMatchObject({ force: true, version: 3 })
})

it('Load theirs asks, then shows the server copy', async () => {
  mockApi(conflicting(theirs))
  renderApp('/panels/p1')
  const user = userEvent.setup()
  await conflict(user)
  await user.click(screen.getByRole('button', { name: 'Load theirs' }))
  await answer(user, 'Discard your changes?')
  expect(await screen.findByRole('region', { name: 'Theirs' })).toBeInTheDocument()
  expect(screen.queryByRole('region', { name: 'Text' })).not.toBeInTheDocument()
})

it('entering edit takes the latest panel, and Save sends its version', async () => {
  const calls = mockApi(conflicting(panel))
  const app = renderApp('/panels/p1')
  const user = userEvent.setup()
  await screen.findByRole('region', { name: 'Level' })
  const key = app.queryClient.getQueryCache().findAll({ queryKey: ['panels'] }).find((q) => q.queryKey.length === 3)!.queryKey
  act(() => { app.queryClient.setQueryData(key, theirs) })
  await user.click(await screen.findByRole('button', { name: 'Edit' }))
  expect(screen.getByRole('region', { name: 'Theirs' })).toBeInTheDocument()
  await user.click(screen.getByRole('button', { name: 'Save' }))
  await screen.findByText('Someone else saved this panel')
  const puts = await Promise.all(calls.filter((r) => r.method === 'PUT').map((r) => r.clone().json()))
  expect(puts.at(-1)).toMatchObject({ version: 4 })
})

it('entering edit then Cancel asks nothing', async () => {
  mockApi(handlers('operator'))
  renderApp('/panels/p1')
  const user = userEvent.setup()
  await user.click(await screen.findByRole('button', { name: 'Edit' }))
  await user.click(screen.getByRole('button', { name: 'Cancel' }))
  expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument()
  expect(screen.getByRole('button', { name: 'Edit' })).toBeInTheDocument()
})

async function openDelete(user: ReturnType<typeof userEvent.setup>) {
  await user.click(await screen.findByRole('button', { name: 'Edit' }))
  await user.click(screen.getByRole('button', { name: 'Add widget' }))
  await user.click(screen.getByRole('button', { name: 'Text' }))
  await user.click(screen.getByRole('button', { name: 'Panel settings' }))
  await user.click(await screen.findByRole('button', { name: 'Delete' }))
  await answer(user, 'Delete this panel?')
}

it('deleting with a dirty draft leaves without a discard prompt', async () => {
  mockApi({ ...handlers('operator'), 'DELETE /api/v1/panels/p1': () => new Response(null, { status: 204 }), 'GET /api/v1/devices': () => json(200, { devices: [] }) })
  const app = renderApp('/panels/p1')
  await openDelete(userEvent.setup())
  await waitFor(() => expect(app.router.state.location.pathname).toBe('/devices'))
  expect(screen.queryByText('Discard your changes?')).not.toBeInTheDocument()
})

it('a failed delete shows the error and stays', async () => {
  mockApi({ ...handlers('operator'), 'DELETE /api/v1/panels/p1': () => json(500, { code: 'boom', message: 'delete failed' }) })
  const app = renderApp('/panels/p1')
  await openDelete(userEvent.setup())
  expect(await screen.findByText('delete failed')).toBeInTheDocument()
  expect(app.router.state.location.pathname).toBe('/panels/p1')
})

it('a 422 outlines the named widget', async () => {
  mockApi({
    ...handlers('operator'),
    'PUT /api/v1/panels/p1': () => json(422, { code: 'invalid_panel', message: 'x', details: { errors: [{ widget: 'w1', message: 'switch takes 1 to 16 targets' }] } }),
  })
  renderApp('/panels/p1')
  const user = userEvent.setup()
  await user.click(await screen.findByRole('button', { name: 'Edit' }))
  await user.click(screen.getByRole('button', { name: 'Save' }))
  expect(await screen.findByText('switch takes 1 to 16 targets')).toBeInTheDocument()
})

it('Cancel with unsaved changes asks first', async () => {
  mockApi(handlers('operator'))
  renderApp('/panels/p1')
  const user = userEvent.setup()
  await user.click(await screen.findByRole('button', { name: 'Edit' }))
  await user.click(screen.getByRole('button', { name: 'Add widget' }))
  await user.click(screen.getByRole('button', { name: 'Text' }))
  await user.click(screen.getByRole('button', { name: 'Cancel' }))
  await answer(user, 'Discard your changes?', false)
  expect(screen.getByRole('button', { name: 'Save' })).toBeInTheDocument()
})

it('no commands go out in edit mode', async () => {
  const pump = { id: 'w1', type: 'switch', title: 'Pump', layout: { x: 0, y: 0, w: 3, h: 2 }, targets: [{ device: 'd1', pin: 4 }] }
  const calls = mockApi({
    ...handlers('operator'),
    'GET /api/v1/panels/p1': () => json(200, { ...panel, doc: { widgets: [pump] } }),
    'GET /api/v1/devices/d1/pins': () => json(200, { pins: [pin(4, { mode: 'output', reported_mode: 'output', value: 0, reported_value: 0 })] }),
  })
  renderApp('/panels/p1')
  const user = userEvent.setup()
  expect(await screen.findByRole('switch', { name: 'Pump' })).not.toHaveAttribute('aria-disabled', 'true')
  await user.click(screen.getByRole('button', { name: 'Edit' }))
  // Base UI's switch is a span, so "disabled" is aria-disabled.
  expect(screen.getByRole('switch', { name: 'Pump' })).toHaveAttribute('aria-disabled', 'true')
  await user.click(screen.getByRole('switch', { name: 'Pump' }))
  expect(calls.some((r) => r.method !== 'GET')).toBe(false)
  expect(screen.getByText('not in edit mode')).toBeInTheDocument()
})
