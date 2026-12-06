import { QueryClient } from '@tanstack/react-query'
import { expect, it } from 'vitest'
import { commandKey } from '@/api/commands'
import { deviceKey, devicesKey, type Device } from '@/api/devices'
import { pinsKey } from '@/api/pins'
import { alertsKey } from '@/api/alerts'
import { telemetryKey, telemetryKeysKey } from '@/api/telemetry'
import { jobsKey, rolloutKey, rolloutsKey } from '@/api/ota'
import { loopKey, type Loop } from '@/api/loop'
import { deployKey } from '@/api/deploys'
import { device, deployOf, doorLamp, loopOf, pin } from '@/test/mockApi'
import { applyEvent } from './events'

it('presence updates the fleet and the device; an unknown device refetches the fleet', () => {
  const qc = new QueryClient()
  const d2: Device = { ...device, id: 'd2', online: false }
  qc.setQueryData(devicesKey('o1'), [device, d2])
  qc.setQueryData(deviceKey('o1', 'd2'), d2)

  applyEvent(qc, 'o1', { type: 'presence', device_id: 'd2', data: { online: true } })
  expect(qc.getQueryData<Device[]>(devicesKey('o1'))?.map((d) => d.online)).toEqual([true, true])
  expect(qc.getQueryData<Device>(deviceKey('o1', 'd2'))?.online).toBe(true)
  expect(Date.parse(qc.getQueryData<Device[]>(devicesKey('o1'))![1].last_seen!)).toBeGreaterThan(Date.now() - 5000)
  expect(qc.getQueryState(devicesKey('o1'))?.isInvalidated).toBe(false)

  applyEvent(qc, 'o1', { type: 'presence', device_id: 'new', data: { online: true } })
  expect(qc.getQueryState(devicesKey('o1'))?.isInvalidated).toBe(true)
  expect(qc.getQueryData(deviceKey('o1', 'new'))).toBeUndefined()
})

it('ota patches the job row, refetches its rollout and the list, and the device once it succeeded', () => {
  const qc = new QueryClient()
  const sent = { id: 'j1', rollout_id: 'r1', device_id: 'd1', status: 'sent', from_version: '1.0.0' }
  qc.setQueryData(jobsKey('o1', 'r1'), [sent])
  qc.setQueryData(rolloutKey('o1', 'r1'), {})
  qc.setQueryData(rolloutKey('o1', 'r2'), {})
  qc.setQueryData(rolloutsKey('o1'), [])
  qc.setQueryData(deviceKey('o1', 'd1'), {})

  const back = { ...sent, status: 'rolled_back', reason: 'the device booted the old image' }
  applyEvent(qc, 'o1', { type: 'ota', device_id: 'd1', data: back })
  expect(qc.getQueryData(jobsKey('o1', 'r1'))).toEqual([back])
  expect(qc.getQueryState(jobsKey('o1', 'r1'))?.isInvalidated).toBe(false)
  expect(qc.getQueryState(rolloutKey('o1', 'r1'))?.isInvalidated).toBe(true)
  expect(qc.getQueryState(rolloutKey('o1', 'r2'))?.isInvalidated).toBe(false)
  expect(qc.getQueryState(rolloutsKey('o1'))?.isInvalidated).toBe(true)
  expect(qc.getQueryState(deviceKey('o1', 'd1'))?.isInvalidated).toBe(false)

  applyEvent(qc, 'o1', { type: 'ota', device_id: 'd1', data: { ...sent, status: 'succeeded' } })
  expect(qc.getQueryState(deviceKey('o1', 'd1'))?.isInvalidated).toBe(true)

  // A job the cached list does not have yet: refetch the list.
  applyEvent(qc, 'o1', { type: 'ota', device_id: 'd2', data: { ...sent, id: 'j2', device_id: 'd2' } })
  expect(qc.getQueryState(jobsKey('o1', 'r1'))?.isInvalidated).toBe(true)
})

it("pins refetches that device's pins only", () => {
  const qc = new QueryClient()
  qc.setQueryData(pinsKey('o1', 'd1'), [pin(2)])
  qc.setQueryData(pinsKey('o1', 'd2'), [pin(2)])
  applyEvent(qc, 'o1', { type: 'pins', device_id: 'd1' })
  applyEvent(qc, 'o1', { type: 'alert', device_id: 'd2', data: {} })
  expect(qc.getQueryState(pinsKey('o1', 'd1'))?.isInvalidated).toBe(true)
  expect(qc.getQueryState(pinsKey('o1', 'd2'))?.isInvalidated).toBe(false)
})

it('telemetry and stats append to the device series, trim to the range and spot new keys', () => {
  const qc = new QueryClient()
  const key = telemetryKey('o1', 'd1', ['sim.temp'], 900)
  const other = telemetryKey('o1', 'd2', ['sim.temp'], 900)
  const before = [{ key: 'sim.temp', points: [{ ts: '2026-01-01T11:40:00Z', v: 1 }, { ts: '2026-01-01T11:50:00Z', v: 2 }] }]
  qc.setQueryData(key, before)
  qc.setQueryData(other, before)
  qc.setQueryData(telemetryKeysKey('o1', 'd1'), ['sim.temp'])

  // 2026-01-01T12:00:00Z; the 11:40 point is older than 15 minutes.
  applyEvent(qc, 'o1', { type: 'telemetry', device_id: 'd1', data: { ts: 1767268800, values: { 'sim.temp': 3 } } })
  expect(qc.getQueryData(key)).toEqual([
    { key: 'sim.temp', points: [{ ts: '2026-01-01T11:50:00Z', v: 2 }, { ts: '2026-01-01T12:00:00.000Z', v: 3 }] },
  ])
  expect(qc.getQueryData(other)).toEqual(before)
  expect(qc.getQueryState(telemetryKeysKey('o1', 'd1'))?.isInvalidated).toBe(false)

  applyEvent(qc, 'o1', { type: 'stats', device_id: 'd1', data: { ts: 1767268830, values: { 'sys.loop.cpu': 23 } } })
  expect(qc.getQueryState(telemetryKeysKey('o1', 'd1'))?.isInvalidated).toBe(true)
})

it('alert invalidates that device’s alerts', () => {
  const qc = new QueryClient()
  qc.setQueryData(alertsKey('o1', 'd1'), [])
  qc.setQueryData(alertsKey('o1', 'd2'), [])
  applyEvent(qc, 'o1', { type: 'alert', device_id: 'd1', data: { id: 'a1' } })
  expect(qc.getQueryState(alertsKey('o1', 'd1'))?.isInvalidated).toBe(true)
  expect(qc.getQueryState(alertsKey('o1', 'd2'))?.isInvalidated).toBe(false)
})

it('live points inside one 6-minute bucket replace the last point; a later one appends', () => {
  const qc = new QueryClient()
  const key = telemetryKey('o1', 'd1', ['sim.temp'], 86400)
  // 2026-01-01T12:00:00Z is the event; the seeded point is 60 s before it, inside the 360 s bucket.
  qc.setQueryData(key, [{ key: 'sim.temp', points: [{ ts: '2026-01-01T11:59:00Z', v: 1 }] }])

  applyEvent(qc, 'o1', { type: 'telemetry', device_id: 'd1', data: { ts: 1767268800, values: { 'sim.temp': 3 } } })
  expect(qc.getQueryData(key)).toEqual([{ key: 'sim.temp', points: [{ ts: '2026-01-01T11:59:00Z', v: 3 }] }])

  // 400 s after the event: outside the bucket, so it appends.
  applyEvent(qc, 'o1', { type: 'telemetry', device_id: 'd1', data: { ts: 1767269200, values: { 'sim.temp': 4 } } })
  expect(qc.getQueryData(key)).toEqual([
    { key: 'sim.temp', points: [{ ts: '2026-01-01T11:59:00Z', v: 3 }, { ts: '2026-01-01T12:06:40.000Z', v: 4 }] },
  ])
})

it('command stores the status, even before the POST reply has', () => {
  const qc = new QueryClient()
  applyEvent(qc, 'o1', { type: 'command', device_id: 'd1', data: { id: 'c1', status: 'rejected', reason: 'busy' } })
  applyEvent(qc, 'o1', { type: 'command', device_id: 'd1', data: { id: 'c2', status: 'ok' } })
  expect(qc.getQueryData(commandKey('o1', 'd1', 'c1'))).toEqual({ id: 'c1', status: 'rejected', reason: 'busy' })
  expect(qc.getQueryData(commandKey('o1', 'd1', 'c2'))).toEqual({ id: 'c2', status: 'ok', reason: '' })
})

it('loop patches the reported state of a cached loop and leaves an uncached one alone', () => {
  const qc = new QueryClient()
  qc.setQueryData(loopKey('o1', 'd1'), loopOf(doorLamp, { reported_id: 'b0', reported_state: 'stop' }))

  applyEvent(qc, 'o1', { type: 'loop', device_id: 'd1', data: { id: '0a1b2c3d', state: 'fault', r: 'watchdog' } })
  expect(qc.getQueryData<Loop>(loopKey('o1', 'd1'))).toMatchObject({ reported_id: '0a1b2c3d', reported_state: 'fault', reported_r: 'watchdog' })
  expect(qc.getQueryState(loopKey('o1', 'd1'))?.isInvalidated).toBe(true) // the desired run is refetched
  applyEvent(qc, 'o1', { type: 'loop', device_id: 'd1', data: { id: '0a1b2c3d', state: 'run' } })
  expect(qc.getQueryData<Loop>(loopKey('o1', 'd1'))).toMatchObject({ reported_state: 'run', reported_r: undefined })
  // A param change carries no state: the reported state stays, and the loop is refetched.
  applyEvent(qc, 'o1', { type: 'loop', device_id: 'd1', data: null })
  expect(qc.getQueryData<Loop>(loopKey('o1', 'd1'))).toMatchObject({ reported_state: 'run' })
  applyEvent(qc, 'o1', { type: 'loop', device_id: 'd2', data: { state: 'run' } })
  expect(qc.getQueryData(loopKey('o1', 'd2'))).toBeUndefined()
})

it('deploy refetches the deploy, and on done the device and its loop', () => {
  const qc = new QueryClient()
  qc.setQueryData(deployKey('o1', 'd1'), deployOf({ stage: 'building' }))
  qc.setQueryData(deviceKey('o1', 'd1'), device)
  qc.setQueryData(loopKey('o1', 'd1'), loopOf(doorLamp))
  const stale = (k: readonly unknown[]) => qc.getQueryState(k)?.isInvalidated

  applyEvent(qc, 'o1', { type: 'deploy', device_id: 'd1', data: { id: 'dp1', stage: 'flashing', version: '1.2.0+0a1b2c3d' } })
  expect(stale(deployKey('o1', 'd1'))).toBe(true)
  expect(stale(deviceKey('o1', 'd1'))).toBe(false)

  applyEvent(qc, 'o1', { type: 'deploy', device_id: 'd1', data: { id: 'dp1', stage: 'done', version: '1.2.0+0a1b2c3d' } })
  expect(stale(deviceKey('o1', 'd1'))).toBe(true)
  expect(stale(loopKey('o1', 'd1'))).toBe(true)
})

it('a device event refetches the fleet and that device, not its pins', () => {
  const qc = new QueryClient()
  qc.setQueryData(devicesKey('o1'), [device])
  qc.setQueryData(deviceKey('o1', 'd1'), device)
  qc.setQueryData(pinsKey('o1', 'd1'), [])
  applyEvent(qc, 'o1', { type: 'device', device_id: 'd1' })
  expect(qc.getQueryState(devicesKey('o1'))?.isInvalidated).toBe(true)
  expect(qc.getQueryState(deviceKey('o1', 'd1'))?.isInvalidated).toBe(true)
  expect(qc.getQueryState(pinsKey('o1', 'd1'))?.isInvalidated).toBe(false)
})

it('a panel event refreshes the panel list and open panels', () => {
  const qc = new QueryClient()
  qc.setQueryData(['panels', 'o1'], [])
  qc.setQueryData(['panels', 'o1', 'p1'], {})
  applyEvent(qc, 'o1', { type: 'panel', device_id: '', data: { id: 'p1', op: 'upsert' } })
  expect(qc.getQueryState(['panels', 'o1'])?.isInvalidated).toBe(true)
  expect(qc.getQueryState(['panels', 'o1', 'p1'])?.isInvalidated).toBe(true)
})
