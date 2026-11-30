import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it, vi } from 'vitest'
import { device, firmware, job, json, mockApi, rollout, session } from '@/test/mockApi'
import { renderApp } from '@/test/render'

afterEach(() => vi.restoreAllMocks())

it('rolls an image out to the board, explains no_devices, then rolls out to a selection', async () => {
  let refuse = true
  const calls = mockApi({
    'GET /api/v1/auth/me': () => json(200, session),
    'GET /api/v1/firmware': () => json(200, { firmware: [firmware] }),
    'GET /api/v1/devices': () =>
      json(200, {
        devices: [
          device,
          { ...device, id: 'd2', name: 'Shed' },
          { ...device, id: 'd3', name: 'Barn', fw_version: '1.1.0' },
          { ...device, id: 'd4', name: 'Garage', board: 'other-board' },
        ],
      }),
    'POST /api/v1/rollouts': () =>
      refuse
        ? ((refuse = false), json(409, { code: 'no_devices', message: 'no device needs this update' }))
        : json(201, rollout),
    'GET /api/v1/rollouts/r1': () => json(200, rollout),
    'GET /api/v1/rollouts/r1/jobs': () => json(200, { jobs: [job] }),
  })
  const confirm = vi.spyOn(window, 'confirm').mockReturnValue(true)
  renderApp('/ota/firmware/fw1')
  const user = userEvent.setup()

  await screen.findByRole('heading', { name: 'esp32-devkit 1.1.0' })
  expect(screen.getByText('Shed')).toBeInTheDocument()
  expect(screen.queryByText('Garage')).not.toBeInTheDocument()
  expect(screen.queryByLabelText('Select Barn')).not.toBeInTheDocument()

  await user.click(screen.getByRole('button', { name: 'Roll out to every device' }))
  expect(confirm).toHaveBeenLastCalledWith('Update every esp32-devkit device to 1.1.0?')
  expect(await screen.findByRole('alert')).toHaveTextContent('Every device is already on this version or updating.')

  await user.click(screen.getByLabelText('Select Shed'))
  await user.click(screen.getByRole('button', { name: 'Roll out to 1 selected' }))
  expect(confirm).toHaveBeenLastCalledWith('Update 1 esp32-devkit device to 1.1.0?')
  await screen.findByRole('heading', { name: 'Rollout of 1.1.0 to esp32-devkit' })

  const posts = calls.filter((r) => r.method === 'POST' && r.url.endsWith('/api/v1/rollouts'))
  expect(await posts[0].json()).toEqual({ firmware_id: 'fw1' })
  expect(await posts[1].json()).toEqual({ firmware_id: 'fw1', devices: ['d2'] })
})
