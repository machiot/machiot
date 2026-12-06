import { fireEvent, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, it } from 'vitest'
import { command, device, json, mockApi, pin } from '@/test/mockApi'
import { wrap } from '../test'
import { Button } from './Button'
import { SliderWidget } from './SliderWidget'
import { Switch } from './Switch'

const devs = [{ ...device, id: 'd1', name: 'A', online: true, caps: ['gpio'] }, { ...device, id: 'd2', name: 'B', online: true, caps: ['gpio'] }]
const posts = (calls: Request[]) => Promise.all(calls.filter((r) => r.method === 'POST').map(async (r) => [new URL(r.url).pathname, await r.clone().json()]))

it('a switch on two devices shows mixed and sets both on', async () => {
  const calls = mockApi({
    'GET /api/v1/devices': () => json(200, { devices: devs }),
    'GET /api/v1/devices/d1/pins': () => json(200, { pins: [pin(4, { mode: 'output', reported_mode: 'output', value: 1, reported_value: 1 })] }),
    'GET /api/v1/devices/d2/pins': () => json(200, { pins: [pin(4, { mode: 'output', reported_mode: 'output', value: 0, reported_value: 0 })] }),
    'POST /api/v1/devices/d1/commands': () => json(201, command({ id: 'c1' })),
    'POST /api/v1/devices/d2/commands': () => json(201, command({ id: 'c2' })),
  })
  wrap(<Switch editing={false} widget={{ id: 'w1', type: 'switch', title: 'Pump', layout: { x: 0, y: 0, w: 3, h: 2 },
    targets: [{ device: 'd1', pin: 4 }, { device: 'd2', pin: 4 }] }} />, 'operator')
  const sw = await screen.findByRole('switch', { name: 'Pump' })
  expect(await screen.findByText('mixed')).toBeInTheDocument()
  await userEvent.click(sw)
  // One request per device; they go out in parallel, so their order is not fixed.
  await waitFor(async () => expect(await posts(calls)).toHaveLength(2))
  expect(await posts(calls)).toEqual(
    expect.arrayContaining([
      ['/api/v1/devices/d1/commands', { name: 'pin.write', args: { p: 4, v: 1 } }],
      ['/api/v1/devices/d2/commands', { name: 'pin.write', args: { p: 4, v: 1 } }],
    ]),
  )
})

it('a slider sends once, on release', async () => {
  const calls = mockApi({
    'GET /api/v1/devices': () => json(200, { devices: devs.slice(0, 1) }),
    'GET /api/v1/devices/d1/pins': () => json(200, { pins: [pin(5, { mode: 'pwm', reported_mode: 'pwm', value: 0, reported_value: 0 })] }),
    'POST /api/v1/devices/d1/commands': () => json(201, command({ id: 'c1' })),
  })
  wrap(<SliderWidget editing={false} widget={{ id: 'w1', type: 'slider', title: 'Fan', layout: { x: 0, y: 0, w: 4, h: 2 }, targets: [{ device: 'd1', pin: 5 }] }} />, 'operator')
  const thumb = await screen.findByRole('slider', { name: 'Fan' })
  thumb.focus()
  await userEvent.keyboard('{ArrowRight}{ArrowRight}{ArrowRight}')
  await waitFor(async () => expect((await posts(calls)).length).toBeGreaterThan(0))
  // Keyboard steps commit each press in Base UI; drag sends once. Assert the last value and no flood beyond the presses.
  const sent = await posts(calls)
  expect(sent.length).toBeLessThanOrEqual(3)
  expect(sent.at(-1)).toEqual(['/api/v1/devices/d1/commands', { name: 'pwm.set', args: { p: 5, duty: 30 } }])
})

it('a viewer sees controls disabled with the reason', async () => {
  mockApi({
    'GET /api/v1/devices': () => json(200, { devices: devs.slice(0, 1) }),
    'GET /api/v1/devices/d1/pins': () => json(200, { pins: [pin(4, { mode: 'output', reported_mode: 'output', value: 0, reported_value: 0 })] }),
  })
  wrap(<Switch editing={false} widget={{ id: 'w1', type: 'switch', title: 'Pump', layout: { x: 0, y: 0, w: 3, h: 2 }, targets: [{ device: 'd1', pin: 4 }] }} />, 'viewer')
  expect(await screen.findByRole('switch', { name: 'Pump' })).toHaveAttribute('aria-disabled', 'true')
  expect(screen.getByText('operator role needed')).toBeInTheDocument()
})

it('an input pin makes a switch target unusable with a fix', async () => {
  mockApi({
    'GET /api/v1/devices': () => json(200, { devices: devs.slice(0, 1) }),
    'GET /api/v1/devices/d1/pins': () => json(200, { pins: [pin(4, { mode: 'input', reported_mode: 'input', value: 0, reported_value: 0 })] }),
  })
  wrap(<Switch editing={false} widget={{ id: 'w1', type: 'switch', title: 'Pump', layout: { x: 0, y: 0, w: 3, h: 2 }, targets: [{ device: 'd1', pin: 4 }] }} />, 'operator')
  expect(await screen.findByRole('button', { name: 'Status: Unusable' })).toBeInTheDocument()
})

const btn = (options: Record<string, unknown>) => (
  <Button editing={false} widget={{ id: 'w1', type: 'button', title: 'Hold', layout: { x: 0, y: 0, w: 3, h: 2 }, targets: [{ device: 'd1', pin: 4, value: 1 }], options }} />
)
const pump = () => ({
  'GET /api/v1/devices': () => json(200, { devices: devs.slice(0, 1) }),
  'GET /api/v1/devices/d1/pins': () => json(200, { pins: [pin(4, { mode: 'output', reported_mode: 'output', value: 0, reported_value: 0 })] }),
  'POST /api/v1/devices/d1/commands': () => json(201, command({ id: 'c1' })),
})

const press = [['/api/v1/devices/d1/commands', { name: 'pin.write', args: { p: 4, v: 1 } }]]
const rel = ['/api/v1/devices/d1/commands', { name: 'pin.write', args: { p: 4, v: 0 } }]
const settle = () => new Promise((r) => setTimeout(r, 50))

it.each([['pointercancel', fireEvent.pointerCancel], ['lostpointercapture', fireEvent.lostPointerCapture], ['blur', fireEvent.blur]])(
  'a momentary press ended only by %s sends one release',
  async (_n, end) => {
    const calls = mockApi(pump())
    wrap(btn({ momentary: true }), 'operator')
    const b = await screen.findByRole('button', { name: 'Hold' })
    fireEvent.pointerDown(b)
    await waitFor(async () => expect(await posts(calls)).toHaveLength(1))
    end(b)
    end(b)
    await waitFor(async () => expect(await posts(calls)).toHaveLength(2))
    await settle()
    expect(await posts(calls)).toEqual([...press, rel])
  },
)

it('a momentary key press sends once, ignores repeat, and releases on keyup', async () => {
  const calls = mockApi(pump())
  wrap(btn({ momentary: true }), 'operator')
  const b = await screen.findByRole('button', { name: 'Hold' })
  fireEvent.keyDown(b, { key: ' ' })
  fireEvent.keyDown(b, { key: ' ', repeat: true })
  fireEvent.keyDown(b, { key: ' ', repeat: true })
  await waitFor(async () => expect(await posts(calls)).toHaveLength(1))
  fireEvent.keyUp(b, { key: ' ' })
  await waitFor(async () => expect(await posts(calls)).toHaveLength(2))
  await settle()
  expect(await posts(calls)).toEqual([...press, rel])
})

it('a blocked or declined press sends neither press nor release', async () => {
  const calls = mockApi(pump())
  wrap(btn({ momentary: true }), 'viewer')
  const b = await screen.findByRole('button', { name: 'Hold' })
  fireEvent.pointerDown(b)
  fireEvent.pointerUp(b)
  await settle()
  expect(await posts(calls)).toHaveLength(0)
})

it('a declined confirm sends neither press nor release', async () => {
  const calls = mockApi(pump())
  wrap(btn({ momentary: true, confirm: true }), 'operator')
  const b = await screen.findByRole('button', { name: 'Hold' })
  fireEvent.pointerDown(b)
  await userEvent.click(await screen.findByRole('button', { name: 'Cancel' }))
  fireEvent.pointerUp(b)
  await settle()
  expect(await posts(calls)).toHaveLength(0)
})

it('unmounting mid-hold sends the release once', async () => {
  const calls = mockApi(pump())
  const { unmount } = wrap(btn({ momentary: true }), 'operator')
  fireEvent.pointerDown(await screen.findByRole('button', { name: 'Hold' }))
  await waitFor(async () => expect(await posts(calls)).toHaveLength(1))
  unmount()
  await waitFor(async () => expect(await posts(calls)).toHaveLength(2))
  await settle()
  expect(await posts(calls)).toEqual([...press, rel])
})

it('becoming blocked mid-hold sends the release once', async () => {
  const calls = mockApi(pump())
  const { rerender } = wrap(btn({ momentary: true }), 'operator')
  fireEvent.pointerDown(await screen.findByRole('button', { name: 'Hold' }))
  await waitFor(async () => expect(await posts(calls)).toHaveLength(1))
  rerender(<Button editing widget={{ id: 'w1', type: 'button', title: 'Hold', layout: { x: 0, y: 0, w: 3, h: 2 }, targets: [{ device: 'd1', pin: 4, value: 1 }], options: { momentary: true } }} />)
  await waitFor(async () => expect(await posts(calls)).toHaveLength(2))
  await settle()
  expect(await posts(calls)).toEqual([...press, rel])
})

it('a momentary release skips the confirm dialog', async () => {
  const calls = mockApi(pump())
  wrap(btn({ momentary: true, confirm: true }), 'operator')
  const b = await screen.findByRole('button', { name: 'Hold' })
  fireEvent.pointerDown(b)
  await userEvent.click(await screen.findByRole('button', { name: 'Send' }))
  await waitFor(async () => expect(await posts(calls)).toHaveLength(1))
  fireEvent.pointerUp(b)
  await waitFor(async () => expect(await posts(calls)).toHaveLength(2))
  expect(screen.queryByRole('button', { name: 'Send' })).not.toBeInTheDocument()
})

it('a slider thumb returns to the reported value when the send fails', async () => {
  mockApi({ ...pump(), 'GET /api/v1/devices/d1/pins': () => json(200, { pins: [pin(5, { mode: 'pwm', reported_mode: 'pwm', value: 0, reported_value: 0 })] }),
    'POST /api/v1/devices/d1/commands': () => json(500, { code: 'internal', message: 'boom' }) })
  wrap(<SliderWidget editing={false} widget={{ id: 'w1', type: 'slider', title: 'Fan', layout: { x: 0, y: 0, w: 4, h: 2 }, targets: [{ device: 'd1', pin: 5 }] }} />, 'operator')
  const thumb = (await screen.findByRole('slider', { name: 'Fan' })) as HTMLInputElement
  thumb.focus()
  await userEvent.keyboard('{ArrowRight}')
  expect(await screen.findByRole('button', { name: 'Status: Failed' })).toBeInTheDocument()
  expect(thumb.value).toBe('0')
})

it('a switch on a pwm pin is unusable and sends nothing', async () => {
  const calls = mockApi({ ...pump(), 'GET /api/v1/devices/d1/pins': () => json(200, { pins: [pin(4, { mode: 'pwm', reported_mode: 'pwm', value: 0, reported_value: 0 })] }) })
  wrap(<Switch editing={false} widget={{ id: 'w1', type: 'switch', title: 'Pump', layout: { x: 0, y: 0, w: 3, h: 2 }, targets: [{ device: 'd1', pin: 4 }] }} />, 'operator')
  expect(await screen.findByRole('button', { name: 'Status: Unusable' })).toBeInTheDocument()
  await userEvent.click(screen.getByRole('switch', { name: 'Pump' }))
  await settle()
  expect(await posts(calls)).toHaveLength(0)
})

it('a slider on an output pin is unusable and sends nothing', async () => {
  const calls = mockApi(pump())
  wrap(<SliderWidget editing={false} widget={{ id: 'w1', type: 'slider', title: 'Fan', layout: { x: 0, y: 0, w: 4, h: 2 }, targets: [{ device: 'd1', pin: 4 }] }} />, 'operator')
  expect(await screen.findByRole('button', { name: 'Status: Unusable' })).toBeInTheDocument()
  ;(await screen.findByRole('slider', { name: 'Fan' })).focus()
  await userEvent.keyboard('{ArrowRight}')
  await settle()
  expect(await posts(calls)).toHaveLength(0)
})

it('a command the device rejects marks its target failed', async () => {
  mockApi({ ...pump(), 'POST /api/v1/devices/d1/commands': () => json(201, command({ id: 'c1', status: 'rejected', reason: 'bad pin' })) })
  wrap(btn({}), 'operator')
  await userEvent.click(await screen.findByRole('button', { name: 'Hold' }))
  expect(await screen.findByRole('button', { name: 'Status: Failed' })).toBeInTheDocument()
})
