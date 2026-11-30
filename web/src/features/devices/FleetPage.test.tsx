import { act, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, it } from 'vitest'
import type { Device } from '@/api/devices'
import { sockets } from '@/test/fakeWs'
import { device, json, mockApi, session } from '@/test/mockApi'
import { renderApp } from '@/test/render'

const devices: Device[] = [
  device,
  { ...device, id: 'd2', name: 'Garage', board: 'esp8266-nodemcu', fw_version: '0.9.0', online: false },
  { ...device, id: 'd3', name: 'Old', status: 'revoked', online: false, last_seen: null },
]
const names = () => screen.queryAllByRole('link', { name: /^(Greenhouse|Garage|Old)$/ }).map((a) => a.textContent)
const row = async (name: string) => (await screen.findByRole('link', { name })).closest('tr')!

it('lists, filters and searches the fleet, with live presence', async () => {
  mockApi({ 'GET /api/v1/auth/me': () => json(200, session), 'GET /api/v1/devices': () => json(200, { devices }) })
  renderApp('/devices')
  const user = userEvent.setup()

  await row('Greenhouse')
  expect(names()).toEqual(['Greenhouse']) // online only by default
  await user.selectOptions(screen.getByLabelText('Status'), 'all')
  expect(within(await row('Garage')).getByText('offline')).toBeInTheDocument()
  expect(within(await row('Garage')).getByText('NodeMCU v3 (ESP8266 ESP-12E)')).toBeInTheDocument()
  expect(within(await row('Old')).getByText('revoked')).toBeInTheDocument()
  expect(within(await row('Old')).getByText('never')).toBeInTheDocument()
  expect(screen.getByRole('link', { name: 'Greenhouse' })).toHaveAttribute('href', '/devices/d1/pins')

  act(() => sockets[0].emit({ type: 'presence', device_id: 'd2', data: { online: true } }))
  expect(within(await row('Garage')).getByText('online')).toBeInTheDocument()

  await user.selectOptions(screen.getByLabelText('Status'), 'online')
  expect(names()).toEqual(['Greenhouse', 'Garage'])
  await user.selectOptions(screen.getByLabelText('Status'), 'revoked')
  expect(names()).toEqual(['Old'])
  await user.selectOptions(screen.getByLabelText('Status'), 'all')
  await user.selectOptions(screen.getByLabelText('Board'), 'esp8266-nodemcu')
  expect(names()).toEqual(['Garage'])
  await user.selectOptions(screen.getByLabelText('Board'), '')
  await user.type(screen.getByLabelText('Search'), '0.9')
  expect(names()).toEqual(['Garage'])
  await user.clear(screen.getByLabelText('Search'))
  await user.type(screen.getByLabelText('Search'), 'nothing')
  expect(screen.getByText('No device matches.')).toBeInTheDocument()
})

it('says when no device is online', async () => {
  mockApi({ 'GET /api/v1/auth/me': () => json(200, session), 'GET /api/v1/devices': () => json(200, { devices: devices.slice(1) }) })
  renderApp('/devices')
  expect(await screen.findByText('No device is online.')).toBeInTheDocument()
})

it('says when there are no devices yet', async () => {
  mockApi({ 'GET /api/v1/auth/me': () => json(200, session), 'GET /api/v1/devices': () => json(200, { devices: [] }) })
  renderApp('/devices')
  expect(await screen.findByText('No devices yet.')).toBeInTheDocument()
})
