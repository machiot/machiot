import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, it, vi } from 'vitest'
import { json, mockApi, session } from '@/test/mockApi'
import { renderApp } from '@/test/render'

vi.mock('./usbFlash', () => ({ canFlash: true, flashAndSetup: vi.fn() }))

function server(networks: () => Promise<Response> | Response) {
  mockApi({
    'GET /api/v1/auth/me': () => json(200, session),
    'GET /api/v1/devices': () => json(200, { devices: [] }),
    'GET /api/v1/wifi-networks': networks,
  })
}

async function openUsbForm() {
  renderApp('/devices/new')
  await userEvent.setup().selectOptions(await screen.findByLabelText('Board'), 'esp8266-nodemcu')
}

it('picks a scanned network or types another', async () => {
  server(() => json(200, { networks: ['Home Net'] }))
  await openUsbForm()
  const user = userEvent.setup()

  const pick = await screen.findByRole('combobox', { name: 'Wi-Fi name' })
  await user.selectOptions(pick, 'Home Net')
  expect(screen.queryByLabelText('Network name')).not.toBeInTheDocument()

  await user.selectOptions(pick, 'Other network…')
  await user.type(screen.getByLabelText('Network name'), 'Office')
  expect(pick).toHaveDisplayValue('Other network…')
})

it('keeps a name typed before the scan came back', async () => {
  let release!: () => void
  const scanned = new Promise<void>((r) => (release = r))
  server(async () => {
    await scanned
    return json(200, { networks: ['Home Net'] })
  })
  await openUsbForm()
  const user = userEvent.setup()

  await user.type(await screen.findByLabelText('Wi-Fi name'), 'Office')
  release()

  const pick = await screen.findByRole('combobox', { name: 'Wi-Fi name' })
  expect(pick).toHaveDisplayValue('Other network…')
  expect(screen.getByLabelText('Network name')).toHaveValue('Office')
})

it('does not let the password manager fill the Wi-Fi password', async () => {
  server(() => json(200, { networks: [] }))
  await openUsbForm()
  expect(await screen.findByLabelText('Wi-Fi password')).toHaveAttribute('autocomplete', 'new-password')
  expect(screen.getByLabelText('Wi-Fi name')).toHaveAttribute('autocomplete', 'off')
})
