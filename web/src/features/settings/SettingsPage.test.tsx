import { screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, it } from 'vitest'
import type { Session } from '@/api/auth'
import { registerSettingsPanels } from '@/extensions'
import { json, mockApi, session } from '@/test/mockApi'
import { renderApp } from '@/test/render'

registerSettingsPanels([{ id: 'sso', title: 'Single sign-on', minRole: 'admin', component: () => <p>SSO panel</p> }])

// RFC 6238's well-known example key, not a real one.
const key = 'JBSWY3DPEHPK3PXP'

it('sends a session that must set up 2FA to settings, then turns 2FA on', async () => {
  let me: Session = { ...session, totp_setup_required: true }
  const calls = mockApi({
    'GET /api/v1/auth/me': () => json(200, me),
    'POST /api/v1/auth/2fa/setup': () =>
      json(200, { secret: key, otpauth_url: `otpauth://totp/machiot:you%40example.com?secret=${key}&issuer=machiot` }),
    'POST /api/v1/auth/2fa/enable': () => {
      me = { ...session, user: { ...session.user, totp_enabled: true } }
      return json(204, null)
    },
  })
  const { router } = renderApp('/devices')
  const user = userEvent.setup()

  expect(await screen.findByRole('status')).toHaveTextContent('Your organisation requires two-factor sign-in.')
  expect(router.state.location.pathname).toBe('/settings')
  await user.type(screen.getByLabelText('Password', { selector: 'input' }), 'my password')
  await user.click(screen.getByRole('button', { name: 'Set up two-factor sign-in' }))
  expect((await screen.findByRole('img', { name: 'QR code for your authenticator app' })).innerHTML).toContain('<svg')
  expect(screen.getByText(key)).toBeInTheDocument()
  const setup = calls.find((r) => r.url.endsWith('/2fa/setup'))!
  expect(await setup.json()).toEqual({ password: 'my password' })

  await user.type(screen.getByLabelText('Authenticator code'), '123456')
  await user.click(screen.getByRole('button', { name: 'Turn on' }))
  expect(await screen.findByText('Two-factor sign-in is on.')).toBeInTheDocument()
  expect(screen.queryByRole('status')).not.toBeInTheDocument()
  expect(screen.queryByText(key)).not.toBeInTheDocument()
  const enable = calls.find((r) => r.url.endsWith('/2fa/enable'))!
  expect(await enable.json()).toEqual({ code: '123456' })
  expect(screen.getByRole('heading', { name: 'Single sign-on' })).toBeInTheDocument()
})

it('turns 2FA off with password and code, and hides admin panels from viewers', async () => {
  let me: Session = { ...session, user: { ...session.user, role: 'viewer', totp_enabled: true } }
  const calls = mockApi({
    'GET /api/v1/auth/me': () => json(200, me),
    'POST /api/v1/auth/2fa/disable': () => {
      me = { ...me, user: { ...me.user, totp_enabled: false } }
      return json(204, null)
    },
  })
  renderApp('/settings')
  const user = userEvent.setup()

  await screen.findByText('Two-factor sign-in is on.')
  expect(screen.queryByRole('heading', { name: 'Single sign-on' })).not.toBeInTheDocument()
  await user.type(screen.getByLabelText('Password', { selector: 'input' }), 'my password')
  await user.type(screen.getByLabelText('Authenticator code'), '654321')
  await user.click(screen.getByRole('button', { name: 'Turn off' }))
  expect(await screen.findByRole('button', { name: 'Set up two-factor sign-in' })).toBeInTheDocument()
  const off = calls.find((r) => r.url.endsWith('/2fa/disable'))!
  expect(await off.json()).toEqual({ password: 'my password', code: '654321' })
})

it('asks for the authenticator code with the password when 2FA is on', async () => {
  let body: unknown
  mockApi({
    'GET /api/v1/auth/me': () => json(200, { ...session, user: { ...session.user, totp_enabled: true } }),
    'POST /api/v1/auth/password': async (r) => {
      body = await r.json()
      return json(204, null)
    },
  })
  renderApp('/settings')
  const user = userEvent.setup()
  const form = await screen.findByRole('region', { name: 'Password' })

  await user.type(within(form).getByLabelText('Current password'), 'right password')
  await user.type(within(form).getByLabelText('Code from your authenticator'), '123456')
  await user.type(within(form).getByLabelText('New password'), 'a new long passphrase')
  await user.click(within(form).getByRole('button', { name: 'Change password' }))
  expect(await within(form).findByText('Password changed. Your other sessions are signed out.')).toBeInTheDocument()
  expect(body).toEqual({ current: 'right password', code: '123456', new: 'a new long passphrase' })
})

it('changes the password, and a wrong current one shows an error without signing out', async () => {
  mockApi({
    'GET /api/v1/auth/me': () => json(200, session),
    'POST /api/v1/auth/password': async (r) =>
      (await r.json()).current === 'right password'
        ? json(204, null)
        : json(401, { code: 'invalid_credentials', message: 'wrong email or password' }),
  })
  renderApp('/settings')
  const user = userEvent.setup()
  const form = await screen.findByRole('region', { name: 'Password' })

  await user.type(within(form).getByLabelText('Current password'), 'wrong password')
  await user.type(within(form).getByLabelText('New password'), 'a new long passphrase')
  await user.click(within(form).getByRole('button', { name: 'Change password' }))
  expect(await within(form).findByRole('alert')).toHaveTextContent('wrong email or password')
  expect(screen.getByRole('heading', { name: 'Settings' })).toBeInTheDocument()

  await user.clear(within(form).getByLabelText('Current password'))
  await user.type(within(form).getByLabelText('Current password'), 'right password')
  await user.type(within(form).getByLabelText('New password'), 'a new long passphrase')
  await user.click(within(form).getByRole('button', { name: 'Change password' }))
  expect(await within(form).findByText('Password changed. Your other sessions are signed out.')).toBeInTheDocument()
  expect(within(form).getByLabelText('New password')).toHaveValue('')
})
