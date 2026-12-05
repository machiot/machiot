import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, it } from 'vitest'
import { json, mockApi, pin } from '@/test/mockApi'
import { answer, renderApp } from '@/test/render'
import { handlers, panel } from './test'

it('save conflict offers Reload theirs or Overwrite; Overwrite sends force', async () => {
  let n = 0
  const calls = mockApi({
    ...handlers('operator'),
    'PUT /api/v1/panels/p1': async (req) => {
      const b = await req.clone().json()
      if (!b.force && n++ === 0) return json(409, { code: 'version_conflict', message: 'changed', details: { version: 4 } })
      return json(200, { ...panel, version: 5, doc: b.doc, name: b.name })
    },
  })
  renderApp('/panels/p1')
  const user = userEvent.setup()
  await user.click(await screen.findByRole('button', { name: 'Edit' }))
  await user.click(screen.getByRole('button', { name: 'Add widget' }))
  await user.click(screen.getByRole('button', { name: 'Text' }))
  await user.click(screen.getByRole('button', { name: 'Save' }))
  await answer(user, 'This panel changed since you opened it')
  const puts = await Promise.all(calls.filter((r) => r.method === 'PUT').map((r) => r.clone().json()))
  expect(puts.at(-1)).toMatchObject({ force: true, version: 3 })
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
