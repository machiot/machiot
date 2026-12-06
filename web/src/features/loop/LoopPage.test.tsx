import { act, fireEvent, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, it } from 'vitest'
import type { Graph, Loop } from '@/api/loop'
import { mockReactFlow } from '@/test/flow'
import { sockets } from '@/test/fakeWs'
import { deployOf, device, doorLamp, json, loopOf, mockApi, pin, seriesReply, session } from '@/test/mockApi'
import { renderApp } from '@/test/render'

mockReactFlow()

/** server stubs the page's API; more adds or overrides handlers. It returns every request made. */
function server({ loop = null as Loop | null, role = 'owner', more = {} as Parameters<typeof mockApi>[0] } = {}) {
  return mockApi({
    'GET /api/v1/auth/me': () => json(200, { ...session, user: { ...session.user, role } }),
    'GET /api/v1/devices/d1': () => json(200, device),
    'GET /api/v1/devices/d1/loop': () => (loop ? json(200, loop) : json(404, { code: 'not_found', message: 'no such device or loop' })),
    ...more,
  })
}

const puts = (calls: Request[]) => calls.filter((r) => r.method === 'PUT')
const posts = (calls: Request[]) => calls.filter((r) => r.method === 'POST')

it('adds a Loop tab that draws the stored graph', async () => {
  server({ loop: loopOf(doorLamp) })
  renderApp('/devices/d1/loop')
  expect(await screen.findByTestId('rf__node-door')).toHaveTextContent('Door')
  expect(screen.getByTestId('rf__node-lamp')).toHaveTextContent('Lamp')
  expect(screen.getByRole('link', { name: 'Loop' })).toHaveAttribute('data-status', 'active')
  expect(screen.getByRole('navigation', { name: 'Palette' })).toBeInTheDocument()
})

it('opens an empty canvas when the device has no loop yet', async () => {
  server()
  renderApp('/devices/d1/loop')
  expect(await screen.findByRole('navigation', { name: 'Palette' })).toBeInTheDocument()
  expect(screen.queryByTestId(/^rf__node-/)).not.toBeInTheDocument()
})

it('gives a viewer no palette', async () => {
  server({ loop: loopOf(doorLamp), role: 'viewer' })
  renderApp('/devices/d1/loop')
  expect(await screen.findByTestId('rf__node-door')).toBeInTheDocument()
  expect(screen.queryByRole('navigation', { name: 'Palette' })).not.toBeInTheDocument()
  expect(screen.queryByRole('button', { name: 'Deploy' })).not.toBeInTheDocument()
  expect(screen.queryByRole('button', { name: 'Stop' })).not.toBeInTheDocument()
})

it('checks the wiring before sending anything', async () => {
  const calls = server({ loop: loopOf({ nodes: [doorLamp.nodes[1]], wires: [] }) })
  renderApp('/devices/d1/loop')
  await userEvent.click(await screen.findByRole('button', { name: 'Validate' }))
  expect(screen.getByRole('list', { name: 'Problems' })).toHaveTextContent('Lamp: input in is not wired')
  expect(screen.getByTestId('rf__node-lamp')).toHaveTextContent('input in is not wired')
  expect(puts(calls)).toEqual([])
})

it('validates with a dry run and outlines the nodes the compiler names', async () => {
  const calls = server({
    loop: loopOf(doorLamp),
    more: {
      'PUT /api/v1/devices/d1/loop': () =>
        json(422, {
          code: 'compile_failed', message: 'the loop does not compile',
          details: { errors: [{ node: 'door', reason: 'reserved_pin', msg: 'pin 4 is reserved' }, { node: '', reason: 'too_many', msg: 'too many nodes' }] },
        }),
    },
  })
  renderApp('/devices/d1/loop')
  await userEvent.click(await screen.findByRole('button', { name: 'Validate' }))
  const problems = await screen.findByRole('list', { name: 'Problems' })
  expect(within(problems).getAllByRole('listitem').map((li) => li.textContent)).toEqual(['Door: pin 4 is reserved', 'too many nodes'])
  expect(screen.getByTestId('rf__node-door')).toHaveTextContent('pin 4 is reserved')
  expect(new URL(puts(calls)[0].url).searchParams.get('dry_run')).toBe('1')
})

it('saves the draft without deploying and lists the warnings', async () => {
  let body: unknown
  const calls = server({
    loop: loopOf(doorLamp),
    more: {
      'PUT /api/v1/devices/d1/loop': async (req) => {
        body = await req.clone().json()
        return json(200, { ...loopOf(doorLamp, { source_id: '11111111', firmware_id: null }), warnings: [{ node: 'lamp', reason: 'cycle', msg: 'cycle through Porch' }] })
      },
    },
  })
  renderApp('/devices/d1/loop')
  await userEvent.click(await screen.findByRole('button', { name: 'Save' }))
  const result = await screen.findByRole('list', { name: 'Result' })
  expect(within(result).getAllByRole('listitem').map((li) => li.textContent)).toEqual(['Saved', 'Warning: Lamp: cycle through Porch'])
  expect(body).toEqual(doorLamp)
  expect(posts(calls)).toEqual([])
  expect(screen.getByLabelText('Status')).toHaveTextContent('not deployed')
  expect(screen.getByRole('status', { name: 'Edited' })).toHaveTextContent('Edited since last deploy')
})

it('deploys: saves, builds the loop without pins on the last recipe, and follows the stages', async () => {
  let recipe: unknown
  const calls = server({
    loop: loopOf(doorLamp),
    more: {
      'GET /api/v1/devices/d1/deploy': () => json(200, deployOf({ stage: 'flashing', recipe: { ...deployOf().recipe, transport: 'ws' } })),
      'PUT /api/v1/devices/d1/loop': () => json(200, loopOf(doorLamp, { firmware_id: null })),
      'POST /api/v1/devices/d1/deploys': async (req) => {
        recipe = await req.clone().json()
        return json(202, deployOf({ id: 'dp2', loop: true, stage: 'queued' }))
      },
    },
  })
  renderApp('/devices/d1/loop')
  await screen.findByRole('region', { name: 'Deploy' }) // the last deploy has loaded
  await userEvent.click(screen.getByRole('button', { name: 'Deploy' }))
  await waitFor(() => expect(posts(calls)).toHaveLength(1))
  expect(puts(calls)).toHaveLength(1)
  expect(recipe).toEqual({ loop: true, recipe: { board: 'esp32-devkit', transport: 'ws', features: ['telem', 'taskman', 'i2c'], log: 1, accept_build_key: true } })
  expect(await screen.findByText('Queued')).toHaveAttribute('aria-current', 'step')
})

it('shows the build errors of a failed compile on the nodes', async () => {
  server({
    loop: loopOf(doorLamp),
    more: {
      'PUT /api/v1/devices/d1/loop': () => json(200, loopOf(doorLamp)),
      'POST /api/v1/devices/d1/deploys': () =>
        json(422, { code: 'compile_failed', message: 'the loop does not compile', details: { errors: [{ node: 'door', reason: 'reserved_pin', msg: 'pin 4 is reserved' }] } }),
    },
  })
  renderApp('/devices/d1/loop')
  await userEvent.click(await screen.findByRole('button', { name: 'Deploy' }))
  expect(await screen.findByRole('list', { name: 'Problems' })).toHaveTextContent('Door: pin 4 is reserved')
})

it('stops and runs the loop and follows the live status', async () => {
  let served = loopOf(doorLamp)
  const calls = server({
    loop: served,
    more: {
      'GET /api/v1/devices/d1/loop': () => json(200, served),
      'POST /api/v1/devices/d1/loop/stop': () => json(200, loopOf(doorLamp, { run: false })),
      'POST /api/v1/devices/d1/loop/run': () => json(200, loopOf(doorLamp, { run: true })),
    },
  })
  renderApp('/devices/d1/loop')
  expect(await screen.findByLabelText('Status')).toHaveTextContent('running')
  await userEvent.click(screen.getByRole('button', { name: 'Stop' }))
  await userEvent.click(await screen.findByRole('button', { name: 'Run' }))
  await waitFor(() => expect(posts(calls).map((r) => new URL(r.url).pathname)).toEqual(['/api/v1/devices/d1/loop/stop', '/api/v1/devices/d1/loop/run']))

  served = loopOf(doorLamp, { reported_state: 'fault', reported_r: 'watchdog' })
  act(() => sockets[0].emit({ type: 'loop', device_id: 'd1', data: { id: '0a1b2c3d', state: 'fault', r: 'watchdog' } }))
  await waitFor(() => expect(screen.getByLabelText('Status')).toHaveTextContent('faulted: watchdog'))
})

it('follows a stop by another operator: the loop event refetches the desired run', async () => {
  let served = loopOf(doorLamp)
  server({ loop: served, more: { 'GET /api/v1/devices/d1/loop': () => json(200, served) } })
  renderApp('/devices/d1/loop')
  expect(await screen.findByRole('button', { name: 'Stop' })).toBeInTheDocument()
  served = loopOf(doorLamp, { run: false, reported_state: 'stop' })
  act(() => sockets[0].emit({ type: 'loop', device_id: 'd1', data: { id: '0a1b2c3d', state: 'stop' } }))
  expect(await screen.findByRole('button', { name: 'Run' })).toBeInTheDocument()
})

it('offers a one-click rebuild to a device on VM firmware', async () => {
  let body: { loop?: boolean } | undefined
  const calls = server({
    loop: loopOf(doorLamp, { reported_state: 'legacy', reported_id: 'b1' }),
    more: {
      'POST /api/v1/devices/d1/deploys': async (req) => {
        body = await req.clone().json()
        return json(202, deployOf({ loop: true, stage: 'queued' }))
      },
    },
  })
  renderApp('/devices/d1/loop')
  const banner = await screen.findByRole('status', { name: 'Redeploy' })
  expect(banner).toHaveTextContent('Redeploy needed')
  expect(screen.getByRole('button', { name: 'Run' })).toBeDisabled()
  await userEvent.click(within(banner).getByRole('button', { name: 'Rebuild and flash' }))
  await waitFor(() => expect(body?.loop).toBe(true))
  expect(puts(calls)).toEqual([]) // the stored graph, unchanged
})

it('has no run control or status before the first save', async () => {
  server()
  renderApp('/devices/d1/loop')
  expect(await screen.findByRole('button', { name: 'Run' })).toBeDisabled()
  expect(screen.queryByLabelText('Status')).not.toBeInTheDocument()
})

/** watched is doorLamp plus a PARAM feeding an EMIT_TELEM; its slots follow the compiler's order. */
const watched: Graph = {
  nodes: [
    ...doorLamp.nodes,
    { id: 'set', type: 'PARAM', params: { name: 'setpoint', default: 20, min: 0, max: 40 }, x: 40, y: 200 },
    { id: 'count', type: 'EMIT_TELEM', label: 'Count', params: { name: 'count' }, x: 240, y: 200 },
  ],
  wires: [...doorLamp.wires, { from: 'set', to: 'count', port: 0 }],
}
const setpoint = (value: number) => ({ name: 'setpoint', value, default: 20, min: 0, max: 40 })
const watchedLoop = (l: Partial<Loop> = {}) => loopOf(watched, { slots: { door: 0, lamp: 1, set: 2, count: 3 }, params: [setpoint(20)], ...l })
const pinsReply = () => json(200, { pins: [pin(4, { reported_mode: 'input_pullup', reported_value: 1 }), pin(2, { reported_mode: 'output', reported_value: 0 })] })
const live = (id: string) => within(screen.getByTestId(`rf__node-${id}`)).getByLabelText('Live value')

it('shows live values in loop mode and follows live telemetry', async () => {
  server({
    loop: watchedLoop(),
    more: { 'GET /api/v1/devices/d1/pins': pinsReply, 'GET /api/v1/devices/d1/telemetry': (req) => seriesReply(req, { count: 7 }) },
  })
  renderApp('/devices/d1/loop')
  await waitFor(() => expect(live('count')).toHaveTextContent('7'))
  expect(live('door')).toHaveTextContent('high')
  expect(live('lamp')).toHaveTextContent('low')
  expect(live('set')).toHaveTextContent('20')

  act(() => sockets[0].emit({ type: 'telemetry', device_id: 'd1', data: { ts: Math.floor(Date.now() / 1000), values: { count: 9 } } }))
  await waitFor(() => expect(live('count')).toHaveTextContent('9'))
})

it('shows no live values while the loop is stopped', async () => {
  server({ loop: watchedLoop({ reported_state: 'stop' }), more: { 'GET /api/v1/devices/d1/pins': pinsReply } })
  renderApp('/devices/d1/loop')
  expect(await screen.findByTestId('rf__node-door')).toBeInTheDocument()
  expect(screen.queryByLabelText('Live value')).not.toBeInTheDocument()
})

it('sets a parameter on the running loop', async () => {
  let body: unknown
  server({
    loop: watchedLoop(),
    more: {
      'PUT /api/v1/devices/d1/loop/params/setpoint': async (req) => {
        body = await req.clone().json()
        return json(200, watchedLoop({ params: [setpoint(25)] }))
      },
    },
  })
  renderApp('/devices/d1/loop')
  const field = await within(await screen.findByRole('region', { name: 'Parameters' })).findByLabelText('setpoint')
  expect(field).toHaveAttribute('max', '40')
  await userEvent.clear(field)
  await userEvent.type(field, '25')
  await userEvent.click(screen.getByRole('button', { name: 'Set setpoint' }))
  await waitFor(() => expect(live('set')).toHaveTextContent('25'))
  expect(body).toEqual({ value: 25 })
})

it('picks a REMOTE source among the other devices, their pins and their loop events', async () => {
  let body: { nodes: { params?: { source?: unknown } }[] } | undefined
  server({
    loop: loopOf({ nodes: [{ id: 'bell', type: 'REMOTE', label: 'Bell', x: 40, y: 80 }], wires: [] }),
    more: {
      'GET /api/v1/devices': () =>
        json(200, { devices: [device, { ...device, id: 'd2', name: 'Porch' }, { ...device, id: 'd3', name: 'Shed', status: 'revoked' }] }),
      'GET /api/v1/devices/d2/loop': () =>
        json(200, loopOf({ nodes: [{ id: 'ring', type: 'EMIT_EVT', label: 'Doorbell' }, { id: 'quiet', type: 'EMIT_EVT' }], wires: [] }, { device_id: 'd2' })),
      'PUT /api/v1/devices/d1/loop': async (req) => {
        body = await req.clone().json()
        return json(200, { source_id: 'x', bytes: 24 })
      },
    },
  })
  renderApp('/devices/d1/loop')
  fireEvent.click(await screen.findByTestId('rf__node-bell'))
  const source = screen.getByLabelText('Source')
  await waitFor(() => expect(within(source).getAllByRole('option').map((o) => o.textContent)).toEqual(['Choose a device', 'Porch']))

  await userEvent.selectOptions(source, 'd2')
  const events = await screen.findByRole('group', { name: 'Loop events' })
  expect(within(events).getAllByRole('option').map((o) => o.textContent)).toEqual(['Doorbell'])
  expect(within(screen.getByRole('group', { name: 'Pins' })).getByRole('option', { name: 'GPIO4' })).toBeInTheDocument()
  await userEvent.selectOptions(screen.getByLabelText('Signal'), 'emit:ring')

  await userEvent.click(screen.getByRole('button', { name: 'Validate' }))
  expect(await screen.findByRole('list', { name: 'Result' })).toHaveTextContent('Valid: 24 bytes')
  expect(body!.nodes[0].params?.source).toEqual({ device: 'd2', emit: 'ring' })
})

it('shows a finished firmware deploy on the Loop tab only when it carries the loop', async () => {
  server({ loop: loopOf(doorLamp), more: { 'GET /api/v1/devices/d1/deploy': () => json(200, deployOf()) } })
  renderApp('/devices/d1/loop')
  expect(await screen.findByRole('button', { name: 'Deploy' })).toBeInTheDocument()
  expect(screen.queryByRole('region', { name: 'Deploy' })).not.toBeInTheDocument()
})

it('shows a finished loop deploy on the Loop tab', async () => {
  server({ loop: loopOf(doorLamp), more: { 'GET /api/v1/devices/d1/deploy': () => json(200, deployOf({ loop: true })) } })
  renderApp('/devices/d1/loop')
  expect(await screen.findByRole('region', { name: 'Deploy' })).toBeInTheDocument()
})

/** lastNoTelem is the last deploy, built with Telemetry off. */
const lastNoTelem = () => json(200, deployOf({ recipe: { ...deployOf().recipe, features: ['taskman', 'i2c'], log: 1 } }))

it('blocks Deploy while the loop emits telemetry into a build with telem off, and points to Firmware', async () => {
  const calls = server({ loop: watchedLoop(), more: { 'GET /api/v1/devices/d1/deploy': lastNoTelem } })
  renderApp('/devices/d1/loop')
  expect(await screen.findByRole('list', { name: 'Conflicts' })).toHaveTextContent('the build needs Telemetry on')
  expect(screen.getByRole('button', { name: 'Deploy' })).toBeDisabled()
  expect(screen.getByRole('link', { name: 'Fix it in the Firmware tab' })).toHaveAttribute('href', '/devices/d1/firmware')
  expect(posts(calls)).toEqual([])
})

it('blocks Rebuild and flash on the same telemetry conflict', async () => {
  server({ loop: watchedLoop({ reported_state: 'legacy', reported_id: 'b1' }), more: { 'GET /api/v1/devices/d1/deploy': lastNoTelem } })
  renderApp('/devices/d1/loop')
  const banner = await screen.findByRole('status', { name: 'Redeploy' })
  expect(await screen.findByRole('list', { name: 'Conflicts' })).toHaveTextContent('the build needs Telemetry on')
  expect(within(banner).getByRole('button', { name: 'Rebuild and flash' })).toBeDisabled()
})

it('imports a loop file onto the canvas, and saves it as drawn', async () => {
  let body: unknown
  server({
    loop: loopOf(doorLamp),
    more: {
      'PUT /api/v1/devices/d1/loop': async (req) => {
        body = await req.clone().json()
        return json(200, loopOf(body as Graph, { source_id: '22222222' }))
      },
    },
  })
  renderApp('/devices/d1/loop')
  await screen.findByTestId('rf__node-door')
  // jsdom's File has no text(); browsers' does.
  const file = (text: string) => Object.assign(new File([text], 'porch.json', { type: 'application/json' }), { text: async () => text })
  await userEvent.upload(screen.getByLabelText('Loop file'), file('{"nodes":[]}'))
  expect(await screen.findByRole('list', { name: 'Problems' })).toHaveTextContent('nodes and wires')
  expect(screen.getByTestId('rf__node-door')).toBeInTheDocument() // a bad file leaves the canvas as it was

  const porch: Graph = { nodes: [{ id: 'tick', type: 'T_TICK', params: { ms: 500 }, label: 'Tick', x: 0, y: 0 }], wires: [] }
  await userEvent.upload(screen.getByLabelText('Loop file'), file(JSON.stringify({ format: 'machiot-loop', version: 1, board: 'esp8266-nodemcu', graph: porch })))
  expect(await screen.findByTestId('rf__node-tick')).toHaveTextContent('Tick')
  expect(screen.queryByTestId('rf__node-door')).not.toBeInTheDocument()
  const result = screen.getByRole('list', { name: 'Result' })
  expect(result).toHaveTextContent('Imported porch.json')
  expect(result).toHaveTextContent('Warning: This file was made for NodeMCU v3 (ESP8266 ESP-12E)')
  await userEvent.click(screen.getByRole('button', { name: 'Save' }))
  await screen.findByText('Saved')
  expect(body).toEqual(porch)
})

it('exports the canvas as a JSON file, for viewers too', async () => {
  server({ loop: loopOf(doorLamp), role: 'viewer' })
  let blob: Blob | undefined
  URL.createObjectURL = (b: Blob) => ((blob = b), 'blob:x')
  URL.revokeObjectURL = () => {}
  const click = HTMLAnchorElement.prototype.click
  let name = ''
  HTMLAnchorElement.prototype.click = function (this: HTMLAnchorElement) { name = this.download }
  try {
    renderApp('/devices/d1/loop')
    await userEvent.click(await screen.findByRole('button', { name: 'Export' }))
    expect(name).toBe('Greenhouse-loop.json')
    const text = await new Promise<string>((ok) => {
      const r = new FileReader() // jsdom's Blob has no text()
      r.onload = () => ok(r.result as string)
      r.readAsText(blob!)
    })
    expect(JSON.parse(text)).toEqual({ format: 'machiot-loop', version: 1, board: 'esp32-devkit', graph: doorLamp })
    expect(screen.queryByRole('button', { name: 'Import' })).not.toBeInTheDocument()
  } finally {
    HTMLAnchorElement.prototype.click = click
  }
})

it('asks before an import replaces unsaved changes', async () => {
  server({ loop: loopOf(doorLamp) })
  renderApp('/devices/d1/loop')
  await screen.findByTestId('rf__node-door')
  const tick = { nodes: [{ id: 'tick', type: 'T_TICK', x: 0, y: 0 }], wires: [] }
  const file = () => Object.assign(new File(['x'], 'tick.json'), { text: async () => JSON.stringify(tick) })
  await userEvent.click(within(screen.getByRole('navigation', { name: 'Palette' })).getAllByRole('button')[0]) // an unsaved edit
  await userEvent.upload(screen.getByLabelText('Loop file'), file())
  const ask = await screen.findByRole('alertdialog')
  expect(ask).toHaveTextContent('Replace your unsaved changes?')
  await userEvent.click(within(ask).getByRole('button', { name: 'Cancel' }))
  await waitFor(() => expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument())
  expect(screen.getByTestId('rf__node-door')).toBeInTheDocument()

  await userEvent.upload(screen.getByLabelText('Loop file'), file())
  await userEvent.click(within(await screen.findByRole('alertdialog')).getByRole('button', { name: 'Import' }))
  expect(await screen.findByTestId('rf__node-tick')).toBeInTheDocument()
  expect(screen.queryByTestId('rf__node-door')).not.toBeInTheDocument()
})

it('loads a ready-made example onto the board\'s pins', async () => {
  let body: unknown
  server({
    more: {
      'PUT /api/v1/devices/d1/loop': async (req) => {
        body = await req.clone().json()
        return json(200, loopOf(body as Graph, { source_id: '33333333' }))
      },
    },
  })
  renderApp('/devices/d1/loop')
  await userEvent.click(await screen.findByRole('button', { name: 'Examples' }))
  await userEvent.click(within(await screen.findByRole('list', { name: 'Examples' })).getByRole('button', { name: 'Use Blink' }))
  expect(await screen.findByTestId('rf__node-led')).toHaveTextContent('LED')
  expect(screen.getByRole('list', { name: 'Result' })).toHaveTextContent('Loaded the Blink example')
  expect(screen.getByRole('list', { name: 'Result' })).toHaveTextContent('Check your wiring: LED on GPIO2')
  await userEvent.click(screen.getByRole('button', { name: 'Save' }))
  await screen.findByText('Saved')
  expect((body as Graph).nodes.map((n) => n.type)).toEqual(['T_TICK', 'TP', 'DOUT'])
})

it('says what an example leaves to do, such as picking a remote source', async () => {
  server()
  renderApp('/devices/d1/loop')
  await userEvent.click(await screen.findByRole('button', { name: 'Examples' }))
  await userEvent.click(within(await screen.findByRole('list', { name: 'Examples' })).getByRole('button', { name: 'Use Follow another device' }))
  expect(await screen.findByTestId('rf__node-remote')).toBeInTheDocument()
  expect(screen.getByRole('list', { name: 'Result' })).toHaveTextContent('Warning: Select Remote switch and pick the device and pin to follow')
})
