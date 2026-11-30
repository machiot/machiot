import { QueryClient } from '@tanstack/react-query'
import { expect, it } from 'vitest'
import { device, json, mockApi, pin } from '@/test/mockApi'
import { boardOf, boards } from './boards'
import { deviceQuery, devicesQuery } from './devices'
import { pinsQuery } from './pins'

it('fetches the fleet, one device and its pins under one org prefix', async () => {
  mockApi({
    'GET /api/v1/devices': () => json(200, { devices: [device] }),
    'GET /api/v1/devices/d1': () => json(200, device),
    'GET /api/v1/devices/d1/pins': () => json(200, { pins: [pin(2)] }),
  })
  const qc = new QueryClient()
  expect(await qc.fetchQuery(devicesQuery('o1'))).toEqual([device])
  expect(await qc.fetchQuery(deviceQuery('o1', 'd1'))).toEqual(device)
  expect(await qc.fetchQuery(pinsQuery('o1', 'd1'))).toEqual([pin(2)])
  expect(pinsQuery('o1', 'd1').queryKey.slice(0, 2)).toEqual(devicesQuery('o1').queryKey)
})

it('reads the board profiles from profiles/', () => {
  expect(boards.map((b) => b.id)).toEqual(expect.arrayContaining(['esp32-devkit', 'esp8266-nodemcu']))
  expect(boardOf('esp32-devkit')?.pins.find((p) => p.p === 6)?.reserved).toBe('connected to SPI flash')
  expect(boardOf('esp32-devkit')?.adc.max).toBe(4095)
  expect(boardOf('nope')).toBeUndefined()
})
