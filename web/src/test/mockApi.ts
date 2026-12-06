import { vi } from 'vitest'
import type { Session } from '@/api/auth'
import type { Command } from '@/api/commands'
import type { Device } from '@/api/devices'
import type { Firmware, OtaJob, Rollout } from '@/api/ota'
import type { Pin } from '@/api/pins'
import type { Bus, I2cDevice } from '@/api/i2c'
import type { Graph, Loop } from '@/api/loop'
import type { Deploy } from '@/api/deploys'
import type { Token, User } from '@/api/users'

type Handler = (req: Request) => Response | Promise<Response>

/** mockApi stubs fetch. Handlers are keyed "METHOD /path"; others get 404. */
export function mockApi(handlers: Record<string, Handler>): Request[] {
  const calls: Request[] = []
  vi.stubGlobal('fetch', async (input: RequestInfo | URL, init?: RequestInit) => {
    const req = input instanceof Request ? input : new Request(input, init)
    calls.push(req.clone())
    const h = handlers[`${req.method} ${new URL(req.url).pathname}`]
    return h ? h(req) : json(404, { code: 'not_found', message: 'no mock for this request' })
  })
  return calls
}

export function json(status: number, body: unknown): Response {
  return new Response(status === 204 ? null : JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })
}

/** seriesReply answers GET …/telemetry with one point a minute old per requested key that has a value. */
export function seriesReply(req: Request, values: Record<string, number>): Response {
  const ts = new Date(Date.now() - 60_000).toISOString()
  const keys = new URL(req.url).searchParams.getAll('key').filter((k) => k in values)
  return json(200, { truncated: false, series: keys.map((key) => ({ key, points: [{ ts, v: values[key] }] })) })
}

export const session: Session = {
  user: { id: 'u1', org_id: 'o1', email: 'you@example.com', role: 'owner', totp_enabled: false, created_at: '2026-01-01T00:00:00Z' },
  csrf_token: 'csrf-1',
  expires_at: '2026-01-01T12:00:00Z',
  totp_setup_required: false,
}

export const device: Device = {
  id: 'd1',
  name: 'Greenhouse',
  board: 'esp32-devkit',
  fw_version: '1.0.0',
  caps: null,
  status: 'active',
  online: true,
  last_seen: '2026-01-01T11:00:00Z',
  created_at: '2026-01-01T00:00:00Z',
}

/** pin is a pin with no desired and no reported state, plus overrides. */
export function pin(n: number, p: Partial<Pin> = {}): Pin {
  return {
    pin: n, mode: '', value: null, fail_safe: null, reported_mode: '', reported_value: null,
    pending: false, updated_at: '2026-01-01T11:00:00Z', ...p,
  }
}

/** busOn is a bus the device runs as asked: SDA 21 / SCL 22 at 100 kHz. */
export const busOn: Bus = {
  desired: { sda: 21, scl: 22, hz: 100000 }, reported: { sda: 21, scl: 22, hz: 100000 }, updated_at: '2026-01-01T11:00:00Z',
}

/** i2cDevice is an SSD1306 attached at 0x3C, plus overrides. */
export function i2cDevice(d: Partial<I2cDevice> = {}): I2cDevice {
  return { addr: 60, driver: 'ssd1306', inited: false, stream_ms: null, range: 1, created_at: '2026-01-01T11:00:00Z', ...d }
}

/** doorLamp is the docs/loop.md §Graph example: a door switch drives a lamp. */
export const doorLamp: Graph = {
  nodes: [
    { id: 'door', type: 'DIN', params: { pin: 4, pull: 'up' }, label: 'Door', x: 40, y: 80 },
    { id: 'lamp', type: 'DOUT', params: { pin: 2, fail_safe: 1 }, label: 'Lamp', x: 240, y: 80 },
  ],
  wires: [{ from: 'door', to: 'lamp', port: 0 }],
}

/** loopOf is a saved loop holding graph, deployed and running, plus overrides. */
export function loopOf(graph: Graph, l: Partial<Loop> = {}): Loop {
  return {
    device_id: 'd1', graph: graph as unknown as Loop['graph'], run: true, params: [], inputs: [], slots: {}, source_id: '0a1b2c3d',
    firmware_id: 'fw1', reported_id: '0a1b2c3d', reported_state: 'run', updated_by: 'user:u1', updated_at: '2026-01-01T11:00:00Z', ...l,
  }
}

/** deployOf is a finished standard deploy of d1, plus overrides. */
export function deployOf(d: Partial<Deploy> = {}): Deploy {
  return {
    id: 'dp1', device_id: 'd1', loop: false, version: '1.2.0+0a1b2c3d', stage: 'done', log_tail: '', created_by: 'user:u1',
    recipe: { board: 'esp32-devkit', transport: 'mqtt', features: ['pins', 'telem', 'taskman', 'i2c'], log: 1, accept_build_key: true },
    created_at: '2026-01-01T11:00:00Z', updated_at: '2026-01-01T11:02:00Z', ...d,
  }
}

export const firmware: Firmware = {
  id: 'fw1', board: 'esp32-devkit', version: '1.1.0', sha256: 'ab'.repeat(32),
  signature: 'MEUCIQ==', size: 912384, created_at: '2026-01-01T10:00:00Z',
}

export const rollout: Rollout = {
  id: 'r1', firmware_id: 'fw1', board: 'esp32-devkit', version: '1.1.0', status: 'running',
  created_by: 'u1', created_at: '2026-01-01T10:05:00Z', jobs: { sent: 1, queued: 1 },
}

export const job: OtaJob = { id: 'j1', rollout_id: 'r1', device_id: 'd1', status: 'sent', from_version: '1.0.0' }

export const member: User = {
  id: 'u2', org_id: 'o1', email: 'ops@example.com', role: 'operator', totp_enabled: false, created_at: '2026-01-02T00:00:00Z',
}

export const token: Token = {
  id: 't1', name: 'laptop', scopes: ['devices:read'], expires_at: '2026-04-01T00:00:00Z', last_used_at: null,
  created_at: '2026-01-01T00:00:00Z',
}

export function command(c: Partial<Command> = {}): Command {
  return {
    id: 'c1', device_id: 'd1', name: 'pin.write', args: {}, status: 'pending', reason: '', result: null,
    exp: '2026-01-01T11:00:30Z', created_by: 'user:u1', created_at: '2026-01-01T11:00:00Z', acked_at: null, attempts: 0, ...c,
  }
}
