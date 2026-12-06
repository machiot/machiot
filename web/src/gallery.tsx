// Dev-only widget gallery: every panel widget on dummy data. Open /gallery.html under `npm run dev`.
// ponytail: fetch is stubbed in-memory, no server needed; state resets on reload.
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import type { PanelWidget } from '@/api/panels'
import { meKey } from '@/api/auth'
import { specs } from '@/features/panels/widgets/registry'
import { widgets } from '@/features/panels/widgets'
import './index.css'

document.documentElement.classList.toggle('dark', matchMedia('(prefers-color-scheme: dark)').matches)

const now = () => new Date().toISOString()
const session = {
  user: { id: 'u1', org_id: 'o1', email: 'you@example.com', role: 'owner', totp_enabled: false, created_at: '2026-01-01T00:00:00Z' },
  csrf_token: 'csrf', expires_at: '2099-01-01T00:00:00Z', totp_setup_required: false,
}
const dev = (id: string, name: string, online: boolean) => ({
  id, name, board: 'esp32-devkit', fw_version: '1.0.0', caps: ['gpio'], status: 'active', online, last_seen: now(), created_at: '2026-01-01T00:00:00Z',
})
const devices = [dev('d1', 'Greenhouse', true), dev('d2', 'Tank', true), dev('d3', 'Barn', false)]
const pin = (n: number, mode: string, v: number) => ({ pin: n, mode, value: v, fail_safe: null, reported_mode: mode, reported_value: v, pending: false, updated_at: now() })
const pins: Record<string, ReturnType<typeof pin>[]> = {
  d1: [pin(2, 'output', 1), pin(4, 'output', 0), pin(5, 'pwm', 600), pin(34, 'input', 23.4)],
  d2: [pin(2, 'output', 0), pin(4, 'output', 1), pin(5, 'pwm', 300), pin(34, 'input', 71)],
  d3: [pin(34, 'input', 0)],
}
const params = [{ name: 'setpoint', value: 22, default: 20, min: 10, max: 35 }]
const loop = (id: string) => ({
  device_id: id, graph: { nodes: [], wires: [] }, run: true, params, slots: {}, source_id: 'abc', firmware_id: 'fw1',
  reported_id: 'abc', reported_state: id === 'd1' ? 'run' : 'stop', updated_by: 'user:u1', updated_at: now(),
})
const series = (key: string, from: number, to: number, phase: number) => {
  const base = key.includes('rssi') ? -62 : 22
  const amp = key.includes('rssi') ? 8 : 4
  const points = Array.from({ length: 60 }, (_, i) => {
    const t = from + ((to - from) * i) / 59
    return { ts: new Date(t).toISOString(), v: +(base + amp * Math.sin(i / 8 + phase) + Math.random()).toFixed(2) }
  })
  return { key, points }
}
const json = (status: number, body: unknown) => new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })

window.fetch = async (input: RequestInfo | URL, init?: RequestInit) => {
  const req = input instanceof Request ? input : new Request(input, init)
  const url = new URL(req.url)
  const p = url.pathname
  let m: RegExpMatchArray | null
  if (p === '/api/v1/auth/me') return json(200, session)
  if (p === '/api/v1/devices') return json(200, { devices })
  if ((m = p.match(/^\/api\/v1\/devices\/(\w+)\/pins$/))) return json(200, { pins: pins[m[1]] ?? [] })
  if ((m = p.match(/^\/api\/v1\/devices\/(\w+)\/loop$/))) return json(200, loop(m[1]))
  if ((m = p.match(/^\/api\/v1\/devices\/(\w+)\/loop\/params\/(\w+)$/))) {
    const { value } = await req.json()
    params.find((x) => x.name === m![2])!.value = value
    return json(200, loop(m[1]))
  }
  if ((m = p.match(/^\/api\/v1\/devices\/(\w+)\/telemetry\/keys$/))) return json(200, { keys: ['env.temp', 'sys.net.rssi'] })
  if ((m = p.match(/^\/api\/v1\/devices\/(\w+)\/telemetry$/))) {
    const to = Date.now()
    const from = url.searchParams.get('from') ? Date.parse(url.searchParams.get('from')!) : to - 3600_000
    const phase = m[1].charCodeAt(1)
    return json(200, { truncated: false, series: url.searchParams.getAll('key').map((k) => series(k, from, to, phase)) })
  }
  if ((m = p.match(/^\/api\/v1\/devices\/(\w+)\/commands$/))) {
    // A command lands at once: the pin reports what was asked.
    const { name, args } = await req.json()
    const pn = pins[m[1]]?.find((x) => x.pin === args.p)
    if (pn) pn.value = pn.reported_value = name === 'pwm.set' ? args.duty : args.v
    return json(201, { id: crypto.randomUUID(), device_id: m[1], name, args, status: 'acked', reason: '', result: null, exp: now(), created_by: 'user:u1', created_at: now(), acked_at: now(), attempts: 1 })
  }
  return json(404, { code: 'not_found', message: `gallery has no mock for ${req.method} ${p}` })
}

const L = (w: number, h: number) => ({ x: 0, y: 0, w, h })
const demo: PanelWidget[] = [
  { id: 'value', type: 'value', title: 'Soil moisture', layout: L(...specs.value.size), targets: [{ device: 'd1', pin: 34 }, { device: 'd2', pin: 34 }], options: { unit: '%', decimals: 1 } },
  { id: 'value-one', type: 'value', title: 'Greenhouse moisture', layout: L(...specs.value.size), targets: [{ device: 'd1', pin: 34 }], options: { unit: '%', decimals: 1 } },
  { id: 'led', type: 'led', title: 'Online', layout: L(...specs.led.size), targets: [{ device: 'd1', presence: true }, { device: 'd2', loop: true }] },
  { id: 'led-on', type: 'led', title: 'Pump running', layout: L(...specs.led.size), targets: [{ device: 'd1', pin: 2 }] },
  { id: 'led-off', type: 'led', title: 'Heater', layout: L(...specs.led.size), targets: [{ device: 'd2', pin: 2 }] },
  { id: 'gauge', type: 'gauge', title: 'Tank level', layout: L(...specs.gauge.size), targets: [{ device: 'd2', pin: 34 }], options: { unit: 'cm', min: 0, max: 100 } },
  { id: 'chart', type: 'chart', title: 'Temperature', layout: L(...specs.chart.size), targets: [{ device: 'd1', telemetry: 'env.temp' }, { device: 'd2', telemetry: 'env.temp' }], options: { range: '1h' } },
  { id: 'status', type: 'status', title: 'Fleet', layout: L(...specs.status.size), targets: devices.map((d) => ({ device: d.id, presence: true })) },
  { id: 'switch', type: 'switch', title: 'Pump', layout: L(...specs.switch.size), targets: [{ device: 'd1', pin: 2 }] },
  { id: 'switch-mixed', type: 'switch', title: 'Valves (mixed)', layout: L(...specs.switch.size), targets: [{ device: 'd1', pin: 4 }, { device: 'd2', pin: 4 }] },
  { id: 'button', type: 'button', title: 'Feeder', layout: L(...specs.button.size), targets: [{ device: 'd1', pin: 4 }], options: { label: 'Dispense', momentary: true } },
  { id: 'slider', type: 'slider', title: 'Fan', layout: L(...specs.slider.size), targets: [{ device: 'd1', pin: 5 }], options: { step: 10 } },
  { id: 'number', type: 'number', title: 'Setpoint', layout: L(...specs.number.size), targets: [{ device: 'd1', param: 'setpoint' }], options: { unit: '°C' } },
  { id: 'text', type: 'text', title: 'Notes', layout: L(...specs.text.size), targets: [], options: { body: 'Water at 6am.\nCheck the filter on Fridays.' } },
  { id: 'offline', type: 'value', title: 'Barn (offline)', layout: L(...specs.value.size), targets: [{ device: 'd3', pin: 34 }] },
] as PanelWidget[]

const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
qc.setQueryData(meKey, session)

function Gallery() {
  return (
    <main className="mx-auto max-w-6xl p-6">
      <h1 className="mb-1 text-xl font-semibold">Widget gallery</h1>
      <p className="mb-6 text-sm text-muted-foreground">Every panel widget on dummy data. Controls work against an in-memory mock.</p>
      <div className="grid grid-cols-12 gap-3" style={{ gridAutoRows: '64px' }}>
        {demo.map((w) => {
          const W = widgets[w.type]
          return (
            <div key={w.id} style={{ gridColumn: `span ${w.layout.w}`, gridRow: `span ${w.layout.h}` }} className="relative">
              <span className="absolute -top-2 right-2 z-10 rounded bg-muted px-1.5 font-mono text-[10px] text-muted-foreground">{w.type}</span>
              <W widget={w} editing={false} />
            </div>
          )
        })}
      </div>
    </main>
  )
}

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <QueryClientProvider client={qc}>
      <Gallery />
    </QueryClientProvider>
  </StrictMode>,
)
