import { screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, expect, it } from 'vitest'
import type { UpdateStatus } from '@/api/updates'
import { json, mockApi, session } from '@/test/mockApi'
import { answer, renderApp } from '@/test/render'

beforeEach(() => {
  sessionStorage.clear()
})

it('notifies admins of a new release, downloads it, and installs after confirmation', async () => {
  let state: UpdateStatus = {
    enabled: true,
    desktop: true,
    auto_download: false,
    current_version: '0.1.0',
    state: 'available',
    latest_version: '0.2.0',
    release_url: 'https://github.com/machiot/machiot/releases/tag/v0.2.0',
    asset_name: 'machiot-0.2.0-windows-setup.exe',
    asset_kind: 'installer',
    asset_size: 2048,
    can_install: false,
  }
  let installed = false

  mockApi({
    'GET /api/v1/auth/me': () => json(200, session),
    'GET /api/v1/devices': () => json(200, { devices: [] }),
    'GET /api/v1/updates': () => json(200, state),
    'POST /api/v1/updates/download': () => {
      state = {
        ...state,
        state: 'downloaded',
        downloaded_path: 'C:\\Users\\test\\AppData\\Roaming\\machiot\\updates\\machiot-0.2.0-windows-setup.exe',
        can_install: true,
      }
      return json(202, state)
    },
    'POST /api/v1/updates/install': () => {
      installed = true
      return json(200, {
        launched: true,
        restarting: true,
        path: state.downloaded_path!,
      })
    },
  })

  renderApp('/devices')
  const user = userEvent.setup()

  const banner = await screen.findByRole('alert')
  expect(banner).toHaveTextContent('Machiot v0.2.0 is available')

  await user.click(within(banner).getByRole('button', { name: 'Download' }))
  expect(await screen.findByText('Machiot v0.2.0 is ready to install')).toBeInTheDocument()

  await user.click(screen.getByRole('button', { name: 'Install update' }))
  await answer(user, 'Install Machiot v0.2.0?')
  expect(installed).toBe(true)
  expect(await screen.findByText('Starting installer for Machiot v0.2.0…')).toBeInTheDocument()
})

it('toggles auto-download and checks for updates in settings, hidden from viewers', async () => {
  let state: UpdateStatus = {
    enabled: true,
    desktop: true,
    auto_download: true,
    current_version: '0.1.0',
    state: 'idle',
    checked_at: '2026-12-06T08:00:00Z',
    can_install: false,
  }

  const calls = mockApi({
    'GET /api/v1/auth/me': () => json(200, session),
    'GET /api/v1/updates': () => json(200, state),
    'PATCH /api/v1/updates': async (r) => {
      const body = (await r.json()) as { auto_download: boolean }
      state = { ...state, auto_download: body.auto_download }
      return json(200, state)
    },
    'POST /api/v1/updates/check': () => {
      state = {
        ...state,
        state: 'available',
        latest_version: '0.2.0',
        asset_name: 'machiot-0.2.0-windows-setup.exe',
        asset_kind: 'installer',
      }
      return json(200, state)
    },
  })

  renderApp('/settings')
  const user = userEvent.setup()

  const card = await screen.findByRole('region', { name: 'Updates' })
  expect(within(card).getByText('You are on the latest release.')).toBeInTheDocument()

  await user.click(within(card).getByRole('switch', { name: 'Download updates automatically' }))
  const patch = calls.find((r) => r.method === 'PATCH' && r.url.endsWith('/api/v1/updates'))!
  expect(await patch.json()).toEqual({ auto_download: false })

  await user.click(within(card).getByRole('button', { name: 'Check for updates' }))
  expect(await within(card).findByRole('button', { name: 'Download v0.2.0' })).toBeInTheDocument()
})

it('hides updates from viewers', async () => {
  mockApi({
    'GET /api/v1/auth/me': () => json(200, { ...session, user: { ...session.user, role: 'viewer' } }),
  })
  renderApp('/settings')
  await screen.findByRole('heading', { name: 'Settings' })
  expect(screen.queryByRole('region', { name: 'Updates' })).not.toBeInTheDocument()
})
