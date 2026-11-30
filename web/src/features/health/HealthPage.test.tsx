import { act, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, it } from 'vitest'
import type { Alert } from '@/api/alerts'
import { sockets } from '@/test/fakeWs'
import { command, device, json, mockApi, seriesReply, session } from '@/test/mockApi'
import { renderApp } from '@/test/render'

const values: Record<string, number> = {
  'sys.task.sample_inputs.avg': 120, 'sys.task.sample_inputs.max': 410, 'sys.task.sample_inputs.ovr': 2,
  'sys.task.sample_inputs.per': 10, 'sys.loop.cpu': 23, 'sys.mem.free': 31840, 'sys.mem.min': 28012,
  'sys.rssi': -61, 'sim.temp': 21.5,
}
const alert: Alert = {
  id: 'a1', device_id: 'd1', kind: 'task_overrun', subject: 'sample_inputs', value: 7,
  message: 'sample_inputs overran 7 times', created_at: '2026-01-01T11:00:00Z',
}

function server(grafana = false) {
  let acked = false
  const shown = () => (acked ? { ...alert, acked_at: '2026-01-01T11:05:00Z', acked_by: 'u1' } : alert)
  return mockApi({
    'GET /api/v1/auth/me': () => json(200, { ...session, grafana }),
    'GET /api/v1/devices/d1': () => json(200, device),
    'GET /api/v1/devices/d1/telemetry/keys': () => json(200, { keys: Object.keys(values).sort() }),
    'GET /api/v1/devices/d1/telemetry': (r) => seriesReply(r, values),
    'POST /api/v1/devices/d1/commands': () => json(201, command({ name: 'config.set' })),
    'GET /api/v1/alerts': () => json(200, { alerts: [shown()] }),
    'POST /api/v1/alerts/a1/ack': () => ((acked = true), json(200, shown())),
  })
}

it('shows vitals, tasks, events and charts live on one page', async () => {
  const calls = server()
  renderApp('/devices/d1/health')
  const user = userEvent.setup()

  const vitals = await screen.findByRole('list', { name: 'Vitals' })
  expect(await within(within(vitals).getByRole('listitem', { name: 'CPU load' })).findByText('23%')).toBeInTheDocument()
  expect(within(within(vitals).getByRole('listitem', { name: 'Wi-Fi signal' })).getByText('Good')).toBeInTheDocument()
  expect(within(vitals).queryByRole('listitem', { name: 'Uptime' })).not.toBeInTheDocument()

  const row = within(await screen.findByRole('table', { name: 'Tasks' })).getByRole('row', { name: /Sample inputs/ })
  expect(await within(row).findByRole('cell', { name: '410 µs' })).toBeInTheDocument()
  expect(within(row).getByRole('cell', { name: '2' })).toHaveClass('text-destructive')
  act(() =>
    sockets[0].emit({ type: 'stats', device_id: 'd1', data: { ts: Math.floor(Date.now() / 1000), values: { 'sys.task.sample_inputs.max': 500 } } }),
  )
  expect(await within(row).findByRole('cell', { name: '500 µs' })).toBeInTheDocument()

  // esp32-devkit bounds sample_inputs to 5–1000 ms.
  const period = within(row).getByLabelText('Period of Sample inputs (ms)')
  await user.type(period, '2000')
  await user.click(within(row).getByRole('button', { name: 'Set' }))
  expect(calls.filter((r) => r.method === 'POST')).toHaveLength(0)
  await user.clear(period)
  await user.type(period, '20')
  await user.click(within(row).getByRole('button', { name: 'Set' }))
  const posts = await Promise.all(calls.filter((r) => r.method === 'POST').map((r) => r.json()))
  expect(posts).toEqual([{ name: 'config.set', args: { k: 'task.sample_inputs.period', v: 20 } }])
  act(() => sockets[0].emit({ type: 'command', device_id: 'd1', data: { id: 'c1', status: 'rejected', reason: 'out_of_range' } }))
  expect(await within(row).findByText('rejected: out of range')).toBeInTheDocument()

  expect(await within(await screen.findByRole('figure', { name: 'CPU load' })).findByText('CPU: 23%')).toBeInTheDocument()
  expect(screen.getByRole('figure', { name: 'Memory' })).toBeInTheDocument()
  expect(screen.queryByRole('figure', { name: 'Network latency' })).not.toBeInTheDocument()
  const temp = screen.getByRole('figure', { name: 'sim.temp' })
  act(() => sockets[0].emit({ type: 'telemetry', device_id: 'd1', data: { ts: Math.floor(Date.now() / 1000), values: { 'sim.temp': 22 } } }))
  expect(await within(temp).findByText('sim.temp: 22')).toBeInTheDocument()
  await user.selectOptions(screen.getByLabelText('Range'), '24 hours')
  await waitFor(() => expect(calls.some((r) => new URL(r.url).searchParams.get('step') === '360')).toBe(true))

  expect(screen.getByText('1 open')).toBeInTheDocument()
  await user.click(screen.getByRole('button', { name: 'Acknowledge sample_inputs overran 7 times' }))
  expect(await screen.findByText('acknowledged')).toBeInTheDocument()
  expect(screen.queryByText('1 open')).not.toBeInTheDocument()
})

it('leaves charts to Grafana when it is on, and old tab links land here', async () => {
  server(true)
  renderApp('/devices/d1/telemetry')
  expect(await screen.findByRole('button', { name: 'Acknowledge sample_inputs overran 7 times' })).toBeInTheDocument()
  expect(screen.getByRole('table', { name: 'Tasks' })).toBeInTheDocument()
  expect(screen.getByRole('list', { name: 'Vitals' })).toBeInTheDocument()
  expect(screen.queryByRole('figure')).not.toBeInTheDocument()
  expect(screen.queryByLabelText('Range')).not.toBeInTheDocument()
})
