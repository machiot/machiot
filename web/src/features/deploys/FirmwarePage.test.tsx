import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, it } from 'vitest'
import type { Deploy } from '@/api/deploys'
import { device, deployOf, doorLamp, json, loopOf, mockApi, session } from '@/test/mockApi'
import { renderApp } from '@/test/render'

function server({ deploy = null as Deploy | null, loop = true, graph = doorLamp, role = 'owner', more = {} as Parameters<typeof mockApi>[0] } = {}) {
  return mockApi({
    'GET /api/v1/auth/me': () => json(200, { ...session, user: { ...session.user, role } }),
    'GET /api/v1/devices/d1': () => json(200, device),
    'GET /api/v1/devices/d1/deploy': () => (deploy ? json(200, deploy) : json(404, { code: 'not_found', message: 'no deploy' })),
    'GET /api/v1/devices/d1/loop': () => (loop ? json(200, loopOf(graph)) : json(404, { code: 'not_found', message: 'no loop' })),
    ...more,
  })
}
const box = (name: string) => screen.getByRole('checkbox', { name })

it('starts from standard, and the preset follows the checkboxes', async () => {
  server()
  renderApp('/devices/d1/firmware')
  expect(await screen.findByLabelText('Preset')).toHaveValue('standard')
  expect(box('Pins')).toBeChecked()
  expect(box('Accept build-key updates')).toBeChecked()
  await userEvent.click(box('I2C'))
  expect(screen.getByLabelText('Preset')).toHaveValue('custom')
  await userEvent.selectOptions(screen.getByLabelText('Preset'), 'minimal')
  expect(box('Telemetry')).not.toBeChecked()
  expect(box('Debug log')).not.toBeChecked()
})

it('shows the pins and loop conflict inline and builds nothing until it is fixed', async () => {
  let body: unknown
  server({
    more: {
      'POST /api/v1/devices/d1/deploys': async (req) => {
        body = await req.clone().json()
        return json(202, deployOf({ stage: 'queued', loop: true }))
      },
    },
  })
  renderApp('/devices/d1/firmware')
  await userEvent.click(await screen.findByRole('checkbox', { name: 'Build in the saved loop' }))
  expect(screen.getByRole('list', { name: 'Conflicts' })).toHaveTextContent('the loop owns the pins')
  expect(screen.getByRole('button', { name: 'Build & flash' })).toBeDisabled()

  await userEvent.click(box('Pins'))
  expect(screen.queryByRole('list', { name: 'Conflicts' })).not.toBeInTheDocument()
  await userEvent.click(screen.getByRole('button', { name: 'Build & flash' }))
  await waitFor(() =>
    expect(body).toEqual({ loop: true, recipe: { board: 'esp32-devkit', transport: 'mqtt', features: ['telem', 'taskman', 'i2c'], log: 1, accept_build_key: true } }),
  )
  expect(await screen.findByText('Queued')).toHaveAttribute('aria-current', 'step')
})

it('refuses a loop that emits telemetry while Telemetry is off, until it is on', async () => {
  server({ graph: { ...doorLamp, nodes: [...doorLamp.nodes, { id: 'count', type: 'EMIT_TELEM', x: 240, y: 200 }] } })
  renderApp('/devices/d1/firmware')
  await userEvent.click(await screen.findByRole('checkbox', { name: 'Build in the saved loop' }))
  await userEvent.click(box('Pins')) // the pins conflict goes; Telemetry is still on
  expect(screen.queryByRole('list', { name: 'Conflicts' })).not.toBeInTheDocument()
  await userEvent.click(box('Telemetry'))
  expect(screen.getByRole('list', { name: 'Conflicts' })).toHaveTextContent('the build needs Telemetry on')
  expect(screen.getByRole('button', { name: 'Build & flash' })).toBeDisabled()
  await userEvent.click(box('Telemetry'))
  expect(screen.queryByRole('list', { name: 'Conflicts' })).not.toBeInTheDocument()
})

it('warns when the build key is turned off, and shows a refusal', async () => {
  server({ more: { 'POST /api/v1/devices/d1/deploys': () => json(503, { code: 'deploys_off', message: 'no fwbuild is configured' }) } })
  renderApp('/devices/d1/firmware')
  await userEvent.click(await screen.findByRole('checkbox', { name: 'Accept build-key updates' }))
  expect(screen.getByText(/only release-signed images/)).toBeInTheDocument()
  await userEvent.click(screen.getByRole('button', { name: 'Build & flash' }))
  expect(await screen.findByRole('alert')).toHaveTextContent('no fwbuild is configured')
})

it('starts from the last deploy and shows it; a viewer cannot build', async () => {
  server({ deploy: deployOf({ recipe: { ...deployOf().recipe, transport: 'http', features: ['telem'], log: 0 } }), loop: false, role: 'viewer' })
  renderApp('/devices/d1/firmware')
  expect(await screen.findByLabelText('Transport')).toHaveValue('http')
  expect(screen.getByLabelText('Preset')).toHaveValue('custom')
  expect(box('Build in the saved loop')).toHaveAttribute('aria-disabled', 'true')
  expect(within(screen.getByRole('region', { name: 'Deploy' })).getByText('Done')).toHaveAttribute('aria-current', 'step')
  expect(screen.queryByRole('button', { name: 'Build & flash' })).not.toBeInTheDocument()
})
