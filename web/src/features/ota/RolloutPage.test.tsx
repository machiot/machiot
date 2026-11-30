import { act, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it, vi } from 'vitest'
import type { OtaJob, Rollout } from '@/api/ota'
import { sockets } from '@/test/fakeWs'
import { device, job, json, mockApi, rollout, session } from '@/test/mockApi'
import { renderApp } from '@/test/render'

afterEach(() => vi.restoreAllMocks())

it('shows progress, updates job rows live, shows rollback reasons and cancels after a confirm', async () => {
  let state: Rollout = rollout
  let jobs: OtaJob[] = [job, { ...job, id: 'j2', device_id: 'd2', status: 'queued' }]
  const calls = mockApi({
    'GET /api/v1/auth/me': () => json(200, session),
    'GET /api/v1/devices': () => json(200, { devices: [device, { ...device, id: 'd2', name: 'Shed' }] }),
    'GET /api/v1/rollouts/r1': () => json(200, state),
    'GET /api/v1/rollouts/r1/jobs': () => json(200, { jobs }),
    'POST /api/v1/rollouts/r1/cancel': () => {
      state = { ...state, status: 'cancelled', jobs: { rolled_back: 1, cancelled: 1 } }
      jobs = [jobs[0], { ...jobs[1], status: 'cancelled' }]
      return json(200, state)
    },
  })
  const confirm = vi.spyOn(window, 'confirm').mockReturnValue(true)
  const { queryClient } = renderApp('/ota/rollouts/r1')
  const user = userEvent.setup()

  await screen.findByRole('heading', { name: 'Rollout of 1.1.0 to esp32-devkit' })
  expect(screen.getByText('0 of 2 finished')).toBeInTheDocument()
  const row = await screen.findByRole('row', { name: /Greenhouse/ })
  expect(within(row).getByText('sent')).toBeInTheDocument()

  // The device came back on the old image: the row changes at once, the counts after a refetch.
  state = { ...state, jobs: { rolled_back: 1, queued: 1 } }
  const back = { ...job, status: 'rolled_back' as const, reason: 'the device booted the old image' }
  jobs = [back, jobs[1]]
  act(() => sockets[0].emit({ type: 'ota', device_id: 'd1', data: back }))
  expect(await within(row).findByText('rolled back')).toBeInTheDocument()
  expect(await within(row).findByText('the device booted the old image')).toBeInTheDocument()
  expect(await screen.findByText('1 of 2 finished')).toBeInTheDocument()

  const invalidate = vi.spyOn(queryClient, 'invalidateQueries')
  await user.click(screen.getByRole('button', { name: 'Cancel rollout' }))
  await waitFor(() => expect(invalidate).toHaveBeenCalledWith({ queryKey: ['ota', 'o1', 'rollouts'], exact: true }))
  expect(confirm).toHaveBeenCalledWith('Cancel the rollout of 1.1.0? Updates already sent still finish.')
  await waitFor(() => expect(screen.queryByRole('button', { name: 'Cancel rollout' })).not.toBeInTheDocument())
  expect(await screen.findByText('2 of 2 finished')).toBeInTheDocument()
  expect(calls.some((r) => r.method === 'POST' && r.url.endsWith('/api/v1/rollouts/r1/cancel'))).toBe(true)
})

it('hides cancel from viewers', async () => {
  mockApi({
    'GET /api/v1/auth/me': () => json(200, { ...session, user: { ...session.user, role: 'viewer' } }),
    'GET /api/v1/devices': () => json(200, { devices: [device] }),
    'GET /api/v1/rollouts/r1': () => json(200, rollout),
    'GET /api/v1/rollouts/r1/jobs': () => json(200, { jobs: [job] }),
  })
  renderApp('/ota/rollouts/r1')
  await screen.findByRole('heading', { name: 'Rollout of 1.1.0 to esp32-devkit' })
  expect(screen.queryByRole('button', { name: 'Cancel rollout' })).not.toBeInTheDocument()
})
