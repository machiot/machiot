import { screen } from '@testing-library/react'
import { expect, it } from 'vitest'
import { device, json, mockApi, session } from '@/test/mockApi'
import { renderApp } from '@/test/render'

const server = (caps: string[] | null) =>
  mockApi({
    'GET /api/v1/auth/me': () => json(200, session),
    'GET /api/v1/devices/d1': () => json(200, { ...device, caps }),
    'GET /api/v1/devices/d1/pins': () => json(200, { pins: [] }),
  })
const tabs = () => screen.getAllByRole('link').filter((a) => a.closest('nav[aria-label="Device"]')).map((a) => a.textContent)

it('shows the tabs of the board profile before the first hello', async () => {
  server(null)
  renderApp('/devices/d1/pins')
  await screen.findByRole('navigation', { name: 'Device' })
  expect(tabs()).toEqual(expect.arrayContaining(['Pins', 'I2C', 'Loop', 'Firmware']))
})

it('hides I2C when the running image left it out, and keeps Loop, which the board can run', async () => {
  server(['ota', 'telem'])
  renderApp('/devices/d1/pins')
  await screen.findByRole('navigation', { name: 'Device' })
  expect(tabs()).not.toContain('I2C')
  expect(tabs()).toEqual(expect.arrayContaining(['Pins', 'Loop']))
})
