import { screen, within } from '@testing-library/react'
import { beforeEach, expect, it } from 'vitest'
import { stubLive } from '@/test/fakeWs'
import { json, mockApi } from '@/test/mockApi'
import { renderApp } from '@/test/render'
import { handlers, panel } from './test'

beforeEach(() => stubLive())

it('marks a public panel with public controls in the sidebar and the header', async () => {
  mockApi({
    ...handlers('operator', { ...panel, public: true, public_controls: true }),
    'GET /api/v1/panels': () => json(200, { panels: [{ id: 'p1', name: 'Greenhouse', icon: 'sprout', position: 0, public: true, public_controls: true }] }),
  })
  renderApp('/panels/p1')
  const header = (await screen.findByRole('heading', { level: 1, name: 'Greenhouse' })).closest('header')!
  expect(within(header).getByRole('img', { name: 'Public' })).toBeInTheDocument()
  expect(within(header).getByText('Public controls')).toBeInTheDocument()
  expect(await screen.findByRole('img', { name: 'Public controls' })).toBeInTheDocument() // the sidebar globe
})

it('shows no badge on a private panel', async () => {
  mockApi(handlers('operator'))
  renderApp('/panels/p1')
  await screen.findByRole('heading', { level: 1, name: 'Greenhouse' })
  expect(screen.queryByRole('img', { name: /^Public/ })).not.toBeInTheDocument()
  expect(screen.queryByText('Public controls')).not.toBeInTheDocument()
})
