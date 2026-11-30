import { screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, it } from 'vitest'
import { json, member, mockApi, session } from '@/test/mockApi'
import { renderApp } from '@/test/render'

const at = '2026-01-05T10:00:00Z'

it('labels events, names actors, links OTA subjects and pages back', async () => {
  const first = [
    { id: 'e3', kind: 'ota_rollout_started', actor_id: 'u1', subject_id: 'r1', ip: '192.0.2.1', detail: '1.1.0', created_at: at },
    { id: 'e2', kind: 'role_changed', actor_id: 'u1', subject_id: 'u2', detail: 'operator->admin', created_at: at },
  ]
  const older = [{ id: 'e1', kind: 'login_failed', ip: '192.0.2.9', detail: 'bad password', created_at: at }]
  const calls = mockApi({
    'GET /api/v1/auth/me': () => json(200, session),
    'GET /api/v1/users': () => json(200, { users: [session.user, member] }),
    'GET /api/v1/security-events': (r) =>
      new URL(r.url).searchParams.get('before') === 'e2'
        ? json(200, { events: older, next: '' })
        : json(200, { events: first, next: 'e2' }),
  })
  renderApp('/security')
  const user = userEvent.setup()

  const started = await screen.findByRole('row', { name: /Rollout started/ })
  expect(within(started).getByRole('link', { name: 'r1' })).toHaveAttribute('href', '/ota/rollouts/r1')
  expect(within(started).getByText('you@example.com')).toBeInTheDocument()
  const changed = screen.getByRole('row', { name: /Role changed/ })
  expect(within(changed).getByText('ops@example.com')).toBeInTheDocument()
  expect(within(changed).getByText('operator->admin')).toBeInTheDocument()
  expect(screen.getByRole('link', { name: 'Security log' })).toBeInTheDocument()

  await user.click(screen.getByRole('button', { name: 'Older events' }))
  expect(await screen.findByRole('row', { name: /Sign-in failed/ })).toBeInTheDocument()
  expect(screen.queryByRole('button', { name: 'Older events' })).not.toBeInTheDocument()
  expect(calls.filter((r) => r.url.includes('/security-events'))).toHaveLength(2)
})
