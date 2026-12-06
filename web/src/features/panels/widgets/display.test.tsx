import { screen } from '@testing-library/react'
import { expect, it, vi } from 'vitest'
import { device, json, mockApi, pin, seriesReply } from '@/test/mockApi'
import { wrap } from '../test'
import { Chart } from './Chart'
import { Gauge } from './Gauge'
import { Led } from './Led'
import { Status } from './Status'
import { Value } from './Value'

vi.mock('@/app/session', async (orig) => ({ ...(await orig<object>()), useOrgId: () => 'o1' }))

it('a value widget shows each target and dims an offline device', async () => {
  mockApi({
    'GET /api/v1/devices': () => json(200, { devices: [{ ...device, id: 'd1', name: 'Pump', online: true }, { ...device, id: 'd2', name: 'Tank', online: false }] }),
    'GET /api/v1/devices/d1/pins': () => json(200, { pins: [pin(34, { reported_mode: 'input', reported_value: 1 })] }),
    'GET /api/v1/devices/d2/pins': () => json(200, { pins: [pin(34, { reported_mode: 'input', reported_value: 0 })] }),
  })
  wrap(<Value editing={false} widget={{ id: 'w1', type: 'value', title: 'Levels', layout: { x: 0, y: 0, w: 3, h: 2 },
    targets: [{ device: 'd1', pin: 34 }, { device: 'd2', pin: 34 }], options: { decimals: 0 } }} />)
  expect(await screen.findByText('Pump · pin 34')).toBeInTheDocument()
  expect(await screen.findByText('1 device offline')).toBeInTheDocument()
  expect(screen.getByRole('button', { name: 'Status: Offline' })).toBeInTheDocument()
})

it('a value with one source shows the value large with its source under it', async () => {
  mockApi({
    'GET /api/v1/devices': () => json(200, { devices: [{ ...device, id: 'd1', name: 'Pump', online: true }] }),
    'GET /api/v1/devices/d1/pins': () => json(200, { pins: [pin(34, { reported_mode: 'input', reported_value: 7 })] }),
  })
  wrap(<Value editing={false} widget={{ id: 'w1', type: 'value', title: 'Level', layout: { x: 0, y: 0, w: 3, h: 2 },
    targets: [{ device: 'd1', pin: 34 }], options: { unit: 'cm' } }} />)
  expect(await screen.findByText('7.0')).toHaveClass('text-3xl')
  expect(screen.getByText('Pump · pin 34')).toBeInTheDocument()
  expect(screen.queryByRole('list')).not.toBeInTheDocument()
})

it('an LED with one source shows one large LED with its source under it', async () => {
  mockApi({
    'GET /api/v1/devices': () => json(200, { devices: [{ ...device, id: 'd1', name: 'Pump', online: true }] }),
    'GET /api/v1/devices/d1/pins': () => json(200, { pins: [pin(2, { reported_mode: 'output', reported_value: 1 })] }),
  })
  wrap(<Led editing={false} widget={{ id: 'w1', type: 'led', title: 'Run', layout: { x: 0, y: 0, w: 3, h: 2 }, targets: [{ device: 'd1', pin: 2 }] }} />)
  expect(await screen.findByText('on')).toBeInTheDocument()
  expect(screen.getByText('Pump · pin 2')).toBeInTheDocument()
  expect(screen.queryByRole('list')).not.toBeInTheDocument()
})

it('a gauge shows the reported value with its decimals, also in its label', async () => {
  mockApi({
    'GET /api/v1/devices': () => json(200, { devices: [{ ...device, id: 'd1', name: 'Pump', online: true }] }),
    'GET /api/v1/devices/d1/pins': () => json(200, { pins: [pin(34, { reported_mode: 'input', reported_value: 7 })] }),
  })
  wrap(<Gauge editing={false} widget={{ id: 'w1', type: 'gauge', title: 'Level', layout: { x: 0, y: 0, w: 3, h: 3 },
    targets: [{ device: 'd1', pin: 34 }], options: { unit: 'cm' } }} />)
  expect(await screen.findByText((_, el) => el?.tagName === 'FIGCAPTION' && el.textContent === '7.0 cm')).toBeInTheDocument()
  expect(screen.getByRole('img', { name: 'Pump · pin 34: 7.0 cm' })).toBeInTheDocument()
})

it('a status widget shows each device online or offline', async () => {
  mockApi({
    'GET /api/v1/devices': () => json(200, { devices: [{ ...device, id: 'd1', name: 'Pump', online: true }, { ...device, id: 'd2', name: 'Tank', online: false }] }),
  })
  wrap(<Status editing={false} widget={{ id: 'w1', type: 'status', title: 'Fleet', layout: { x: 0, y: 0, w: 4, h: 3 },
    targets: [{ device: 'd1', presence: true }, { device: 'd2', presence: true }] }} />)
  expect(await screen.findByText('online')).toBeInTheDocument()
  expect(screen.getByText('offline')).toBeInTheDocument()
  expect(screen.getByText('Tank')).toBeInTheDocument()
})

it('a removed device makes its target unusable without breaking the widget', async () => {
  mockApi({ 'GET /api/v1/devices': () => json(200, { devices: [{ ...device, id: 'd1', name: 'Pump', online: true }] }) })
  wrap(<Led editing={false} widget={{ id: 'w1', type: 'led', title: 'Up', layout: { x: 0, y: 0, w: 3, h: 2 },
    targets: [{ device: 'd1', presence: true }, { device: 'gone', presence: true }] }} />)
  expect(await screen.findByRole('button', { name: 'Status: Unusable' })).toBeInTheDocument()
  expect(screen.getByText('Pump · presence')).toBeInTheDocument()
})

it('a chart of three targets draws distinguishable series and keeps the metric unit', async () => {
  const ds = ['d1', 'd2', 'd3'].map((id, i) => ({ ...device, id, name: `Dev${i + 1}`, online: true }))
  mockApi({
    'GET /api/v1/devices': () => json(200, { devices: ds }),
    ...Object.fromEntries(ds.map((d) => [`GET /api/v1/devices/${d.id}/telemetry`, (req: Request) => seriesReply(req, { 'sys.net.rssi': -60 })])),
  })
  const { container } = wrap(<Chart editing={false} widget={{ id: 'w1', type: 'chart', title: 'Signal', layout: { x: 0, y: 0, w: 6, h: 3 },
    targets: ds.map((d) => ({ device: d.id, telemetry: 'sys.net.rssi' })) }} />)
  expect(await screen.findByText('Dev1 · sys.net.rssi: -60 dBm')).toBeInTheDocument()
  expect(screen.getByText('Dev3 · sys.net.rssi: -60 dBm')).toBeInTheDocument()
  const strokes = [...container.querySelectorAll('polyline')].map((p) => p.getAttribute('stroke'))
  expect(new Set(strokes).size).toBe(3)
})
