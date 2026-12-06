import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, it } from 'vitest'
import { device, json, mockApi } from '@/test/mockApi'
import { answer } from '@/test/render'
import { SharingSettings } from './SharingSettings'
import { panel, wrap } from './test'

const off = { link: false, token: '', has_password: false, display: 'hidden', controls: 'hidden', cap: 'full' }
const on = { ...off, link: true, token: 'TOK', display: 'everyone' }
const controls = {
  ...panel,
  doc: { widgets: [
    { id: 's', type: 'switch', title: 'Pump', layout: { x: 0, y: 0, w: 3, h: 2 }, targets: [{ device: 'd1', pin: 4 }] },
    { id: 'b', type: 'button', title: 'Fan', layout: { x: 3, y: 0, w: 3, h: 2 }, targets: [{ device: 'd2', pin: 5, pwm: true, value: 500 }] },
  ] },
}

function server(s: unknown) {
  return mockApi({
    'GET /api/v1/panels/p1/sharing': () => json(200, s),
    'PUT /api/v1/panels/p1/sharing': async (req) => json(200, { ...(s as object), ...((await req.json()) as object), token: 'TOK' }),
    'POST /api/v1/panels/p1/sharing/regenerate': () => json(200, { ...(s as object), token: 'NEW' }),
    'GET /api/v1/panels/p1': () => json(200, controls),
    'GET /api/v1/devices': () => json(200, { devices: [{ ...device, id: 'd1', name: 'dev_a' }, { ...device, id: 'd2', name: 'dev_b' }] }),
  })
}

const puts = async (calls: Request[]) => Promise.all(calls.filter((r) => r.method === 'PUT').map((r) => r.json()))

it('turns the link on with displays shared and shows the URL', async () => {
  const calls = server(off)
  const user = userEvent.setup()
  wrap(<SharingSettings id="p1" />)
  await user.click(await screen.findByRole('switch', { name: 'Public link' }))
  await waitFor(() => expect(screen.getByRole('textbox', { name: 'Public link URL' })).toHaveValue(`${location.origin}/p/TOK`))
  expect(await puts(calls)).toEqual([{ link: true, display: 'everyone', controls: 'hidden' }])
})

it('lists the exact targets before making controls public', async () => {
  const calls = server(on)
  const user = userEvent.setup()
  wrap(<SharingSettings id="p1" />)
  await user.selectOptions(await screen.findByLabelText('Control widgets'), 'everyone')
  await answer(user, 'Anyone with this link can operate: dev_a pin 4, dev_b PWM 5', false)
  expect(await puts(calls)).toEqual([])
})

it('offers to turn the link off when nothing would be shared', async () => {
  const calls = server(on)
  const user = userEvent.setup()
  wrap(<SharingSettings id="p1" />)
  await user.selectOptions(await screen.findByLabelText('Display widgets'), 'hidden')
  await answer(user, 'Turn the public link off?')
  await waitFor(async () => expect(await puts(calls)).toEqual([{ link: false, display: 'hidden', controls: 'hidden' }]))
})

it('disables what the server cap and a missing password forbid', async () => {
  server({ ...off, cap: 'view' })
  wrap(<SharingSettings id="p1" />)
  const ctl = await screen.findByLabelText('Control widgets')
  const disp = screen.getByLabelText('Display widgets')
  expect(within(ctl).getByRole('option', { name: 'Everyone' })).toBeDisabled()
  expect(within(disp).getByRole('option', { name: 'Everyone' })).toBeEnabled()
  expect(within(disp).getByRole('option', { name: 'Password' })).toBeDisabled()
})

it('sets a password and clears the field', async () => {
  const calls = server(on)
  const user = userEvent.setup()
  wrap(<SharingSettings id="p1" />)
  await user.type(await screen.findByLabelText('Password'), 'correct horse battery')
  await user.click(screen.getByRole('button', { name: 'Set password' }))
  await waitFor(() => expect(screen.getByLabelText('Password')).toHaveValue(''))
  expect(await puts(calls)).toEqual([{ link: true, display: 'everyone', controls: 'hidden', password: 'correct horse battery' }])
})

it('sends one PUT when Set password is double-clicked', async () => {
  const calls = server(on)
  const user = userEvent.setup()
  wrap(<SharingSettings id="p1" />)
  await user.type(await screen.findByLabelText('Password'), 'correct horse battery')
  await user.dblClick(screen.getByRole('button', { name: 'Set password' }))
  await waitFor(() => expect(screen.getByLabelText('Password')).toHaveValue(''))
  expect(await puts(calls)).toHaveLength(1)
})

it('clamps a stored level the cap has since lowered', async () => {
  const calls = server({ ...off, controls: 'everyone', display: 'everyone', cap: 'view' })
  const user = userEvent.setup()
  wrap(<SharingSettings id="p1" />)
  await user.click(await screen.findByRole('switch', { name: 'Public link' }))
  await waitFor(async () => expect(await puts(calls)).toEqual([{ link: true, display: 'everyone', controls: 'hidden' }]))
})

it('removes the password', async () => {
  const calls = server({ ...on, has_password: true })
  const user = userEvent.setup()
  wrap(<SharingSettings id="p1" />)
  await user.click(await screen.findByRole('button', { name: 'Remove' }))
  await waitFor(async () => expect(await puts(calls)).toEqual([{ link: true, display: 'everyone', controls: 'hidden', password: '' }]))
})

it('shows the new link after regenerating', async () => {
  server(on)
  const user = userEvent.setup()
  wrap(<SharingSettings id="p1" />)
  await user.click(await screen.findByRole('button', { name: 'Regenerate' }))
  await answer(user, 'The current link and every unlocked visitor stop working')
  await waitFor(() => expect(screen.getByRole('textbox', { name: 'Public link URL' })).toHaveValue(`${location.origin}/p/NEW`))
})

it('shows the error when a change fails', async () => {
  mockApi({
    'GET /api/v1/panels/p1/sharing': () => json(200, on),
    'PUT /api/v1/panels/p1/sharing': () => json(400, { code: 'bad', message: 'cap forbids that' }),
    'GET /api/v1/panels/p1': () => json(200, controls),
    'GET /api/v1/devices': () => json(200, { devices: [] }),
  })
  const user = userEvent.setup()
  wrap(<SharingSettings id="p1" />)
  await user.click(await screen.findByRole('switch', { name: 'Public link' }))
  expect(await screen.findByRole('alert')).toHaveTextContent('cap forbids that')
})
