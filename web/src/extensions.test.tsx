import { createRoute } from '@tanstack/react-router'
import { screen } from '@testing-library/react'
import { expect, it } from 'vitest'
import { authedRoute } from '@/app/root'
import { registerNavItems, registerRoutes } from '@/extensions'
import { json, mockApi, session } from '@/test/mockApi'
import { renderApp } from '@/test/render'

// Registration runs before createApp, as a SaaS entry point would do it.
registerRoutes([
  createRoute({ getParentRoute: () => authedRoute, path: '/billing', component: () => <h1>Billing</h1> }),
])
registerNavItems([{ to: '/billing', label: 'Billing', minRole: 'admin' }])

it('mounts a registered page and its nav item', async () => {
  mockApi({ 'GET /api/v1/auth/me': () => json(200, session) })
  renderApp('/billing')
  expect(await screen.findByRole('heading', { name: 'Billing' })).toBeInTheDocument()
  expect(screen.getByRole('link', { name: 'Billing' })).toHaveAttribute('href', '/billing')
  expect(screen.getByRole('link', { name: 'OTA' })).toBeInTheDocument()
})

it('hides nav items below their minimum role', async () => {
  mockApi({ 'GET /api/v1/auth/me': () => json(200, { ...session, user: { ...session.user, role: 'viewer' } }) })
  renderApp('/billing')
  await screen.findByRole('heading', { name: 'Billing' })
  expect(screen.queryByRole('link', { name: 'Billing' })).not.toBeInTheDocument()
  expect(screen.getByRole('link', { name: 'Devices' })).toBeInTheDocument()
})
