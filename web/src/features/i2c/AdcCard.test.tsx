import { act, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, it } from 'vitest'
import type { I2cDevice } from '@/api/i2c'
import { sockets } from '@/test/fakeWs'
import { busOn, command, device, i2cDevice, json, mockApi, seriesReply, session } from '@/test/mockApi'
import { renderApp } from '@/test/render'
import { jobLimit, readOps } from './ads1115'

/** server answers the I2C page with one ADS1115 at 0x48 and applies each PATCH to it, as machiotd does. */
function server(d: Partial<I2cDevice> = {}, extra: Parameters<typeof mockApi>[0] = {}) {
  let dev = i2cDevice({ addr: 0x48, driver: 'ads1115', ...d })
  return mockApi({
    'GET /api/v1/auth/me': () => json(200, session),
    'GET /api/v1/devices/d1': () => json(200, device),
    'GET /api/v1/devices/d1/pins': () => json(200, { pins: [] }),
    'GET /api/v1/devices/d1/i2c': () => json(200, busOn),
    'GET /api/v1/devices/d1/i2c/devices': () => json(200, { devices: [dev] }),
    'PATCH /api/v1/devices/d1/i2c/devices/72': async (req) => {
      dev = { ...dev, ...((await req.json()) as Partial<I2cDevice>) }
      return json(200, dev)
    },
    'GET /api/v1/devices/d1/telemetry': (req) => seriesReply(req, {}),
    ...extra,
  })
}

const patches = (calls: Request[]) => Promise.all(calls.filter((q) => q.method === 'PATCH').map((q) => q.json()))

it('reads the four channels and shows them in volts', async () => {
  const r = ['00', '4000', '00', '0000', '00', 'FFFF', '00', '2000']
  const calls = mockApi({
    'GET /api/v1/auth/me': () => json(200, session),
    'GET /api/v1/devices/d1': () => json(200, device),
    'GET /api/v1/devices/d1/pins': () => json(200, { pins: [] }),
    'GET /api/v1/devices/d1/i2c': () => json(200, busOn),
    'GET /api/v1/devices/d1/i2c/devices': () => json(200, { devices: [i2cDevice({ addr: 0x48, driver: 'ads1115' })] }),
    'POST /api/v1/devices/d1/commands': () => json(201, command({ name: 'i2c.xfer' })),
    'GET /api/v1/commands/c1': () => json(200, command({ name: 'i2c.xfer', status: 'ok', result: { r } })),
  })
  const user = userEvent.setup()
  renderApp('/devices/d1/i2c')
  const c = await screen.findByRole('region', { name: 'ADS1115 0x48' })
  await user.click(within(c).getByRole('button', { name: 'Read' }))
  const post = calls.find((q) => q.method === 'POST' && q.url.endsWith('/commands'))!
  expect(await post.json()).toEqual({ name: 'i2c.xfer', args: readOps(0x48, 1) })
  act(() => sockets[0].emit({ type: 'command', device_id: 'd1', data: { id: 'c1', status: 'ok' } }))
  const dl = await within(c).findByLabelText('Channels')
  expect(dl).toHaveTextContent('A02.0480 V')
  expect(dl).toHaveTextContent('A31.0240 V')
  expect(dl).toHaveTextContent('A2-0.0001 V')
})

it('the Stream switch saves the interval and range, then stops the stream', async () => {
  const calls = server()
  const user = userEvent.setup()
  renderApp('/devices/d1/i2c')
  const c = await screen.findByRole('region', { name: 'ADS1115 0x48' })
  const sw = within(c).getByRole('switch', { name: 'Stream' })
  expect(sw).not.toBeChecked()
  expect(within(c).getByLabelText('Interval')).toHaveDisplayValue('1 s')
  await user.selectOptions(within(c).getByLabelText('Interval'), '500 ms')
  await user.selectOptions(within(c).getByLabelText('Range'), '±2.048 V')
  expect(await patches(calls)).toEqual([]) // not streaming: the selects are local
  await user.click(sw)
  await waitFor(() => expect(within(c).getByRole('switch', { name: 'Stream' })).toBeChecked())
  await user.click(within(c).getByRole('switch', { name: 'Stream' }))
  await waitFor(() => expect(within(c).getByRole('switch', { name: 'Stream' })).not.toBeChecked())
  expect(await patches(calls)).toEqual([{ stream_ms: 500, range: 2 }, { stream_ms: null }])
})

it('while streaming, each interval or range change saves that field alone', async () => {
  const calls = server({ stream_ms: 1000, range: 1 })
  const user = userEvent.setup()
  renderApp('/devices/d1/i2c')
  const c = await screen.findByRole('region', { name: 'ADS1115 0x48' })
  expect(within(c).getByRole('switch', { name: 'Stream' })).toBeChecked()
  await user.selectOptions(within(c).getByLabelText('Interval'), '250 ms')
  await waitFor(() => expect(calls.filter((q) => q.method === 'PATCH')).toHaveLength(1))
  await user.selectOptions(within(c).getByLabelText('Range'), '±6.144 V')
  await waitFor(() => expect(calls.filter((q) => q.method === 'PATCH')).toHaveLength(2))
  expect(await patches(calls)).toEqual([{ stream_ms: 250 }, { range: 0 }])
})

it('explains job_limit and shows other refusals as the server words them', async () => {
  server({}, { 'PATCH /api/v1/devices/d1/i2c/devices/72': () => json(422, { code: 'job_limit', message: 'rate' }) })
  const user = userEvent.setup()
  renderApp('/devices/d1/i2c')
  const c = await screen.findByRole('region', { name: 'ADS1115 0x48' })
  await user.click(within(c).getByRole('switch', { name: 'Stream' }))
  expect(await within(c).findByText(jobLimit)).toBeInTheDocument()
  expect(within(c).getByRole('switch', { name: 'Stream' })).not.toBeChecked()
})

it('while streaming, a refused change leaves the selects at the server values', async () => {
  server(
    { stream_ms: 1000, range: 1 },
    { 'PATCH /api/v1/devices/d1/i2c/devices/72': () => json(422, { code: 'job_limit', message: 'rate' }) },
  )
  const user = userEvent.setup()
  renderApp('/devices/d1/i2c')
  const c = await screen.findByRole('region', { name: 'ADS1115 0x48' })
  await user.selectOptions(within(c).getByLabelText('Interval'), '250 ms')
  expect(await within(c).findByText(jobLimit)).toBeInTheDocument()
  expect(within(c).getByLabelText('Interval')).toHaveDisplayValue('1 s')
  await user.selectOptions(within(c).getByLabelText('Range'), '±6.144 V')
  await waitFor(() => expect(within(c).getByLabelText('Range')).toHaveDisplayValue('±4.096 V'))
})

it('passes the server message through for bus_off', async () => {
  server({}, {
    'PATCH /api/v1/devices/d1/i2c/devices/72': () => json(409, { code: 'bus_off', message: 'turn the I2C bus on first' }),
  })
  const user = userEvent.setup()
  renderApp('/devices/d1/i2c')
  const c = await screen.findByRole('region', { name: 'ADS1115 0x48' })
  await user.click(within(c).getByRole('switch', { name: 'Stream' }))
  expect(await within(c).findByText('turn the I2C bus on first')).toBeInTheDocument()
})

it('while streaming, the tiles follow the live feed, Read is off and Charts is one click away', async () => {
  server(
    { stream_ms: 1000, range: 1 },
    {
      'GET /api/v1/auth/me': () => json(200, { ...session, grafana: true }),
      'GET /api/v1/devices/d1/telemetry': (req) => seriesReply(req, { 'ads1115.0x48.a0': 1.5 }),
    },
  )
  renderApp('/devices/d1/i2c')
  const c = await screen.findByRole('region', { name: 'ADS1115 0x48' })
  expect(within(c).getByText('streaming · 1 s')).toBeInTheDocument()
  expect(within(c).getByRole('button', { name: 'Read' })).toBeDisabled()
  expect(within(c).getByRole('link', { name: 'Open in Charts' })).toHaveAttribute('href', '/devices/d1/charts')
  const dl = await within(c).findByLabelText('Channels')
  await waitFor(() => expect(dl).toHaveTextContent('A01.5000 V'))
  act(() =>
    sockets[0].emit({
      type: 'telemetry',
      device_id: 'd1',
      data: { ts: Math.floor(Date.now() / 1000), values: { 'ads1115.0x48.a0': 2, 'ads1115.0x48.a3': 0.5 } },
    }),
  )
  await waitFor(() => expect(dl).toHaveTextContent('A02.0000 V'))
  expect(dl).toHaveTextContent('A30.5000 V')
  expect(dl).toHaveTextContent('A1—')
})

it('hides the stream badge and the Charts link while not streaming', async () => {
  server({}, { 'GET /api/v1/auth/me': () => json(200, { ...session, grafana: true }) })
  renderApp('/devices/d1/i2c')
  const c = await screen.findByRole('region', { name: 'ADS1115 0x48' })
  expect(within(c).queryByText(/^streaming/)).not.toBeInTheDocument()
  expect(within(c).queryByRole('link', { name: 'Open in Charts' })).not.toBeInTheDocument()
  expect(within(c).getByRole('button', { name: 'Read' })).toBeEnabled()
})
