import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, it } from 'vitest'
import { device, json, mockApi, session } from '@/test/mockApi'
import { renderApp } from '@/test/render'

function server(grafana: boolean) {
  return mockApi({
    'GET /api/v1/auth/me': () => json(200, { ...session, grafana }),
    'GET /api/v1/devices/d1': () => json(200, device),
    'GET /api/v1/devices/d1/pins': () => json(200, { pins: [] }),
  })
}

it('frames the IoT pins dashboard for the device when Grafana is on', async () => {
  server(true)
  renderApp('/devices/d1/pins')
  await userEvent.setup().click(await screen.findByRole('link', { name: 'Charts' }))
  const frame = await screen.findByTitle('Charts for Greenhouse')
  expect(frame).toHaveAttribute('src', '/grafana/d/iot-pins/iot-pins?var-device=d1&kiosk&theme=light')
  expect(screen.getByRole('link', { name: /open in grafana/i })).toHaveAttribute(
    'href', '/grafana/d/iot-pins/iot-pins?var-device=d1',
  )
})

it('hides the Charts tab when Grafana is off', async () => {
  server(false)
  renderApp('/devices/d1/pins')
  await screen.findByRole('link', { name: 'Pins' })
  expect(screen.queryByRole('link', { name: 'Charts' })).toBeNull()
})
