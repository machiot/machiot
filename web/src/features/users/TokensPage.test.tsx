import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it, vi } from 'vitest'
import type { Token } from '@/api/users'
import { json, mockApi, session, token } from '@/test/mockApi'
import { renderApp } from '@/test/render'

afterEach(() => vi.restoreAllMocks())

// A made-up value; real secrets never go in tests.
const secret = 'iot_test-value-not-a-real-secret'

it('creates a token, shows its secret once and revokes after a confirm', async () => {
  let tokens: Token[] = [token]
  const calls = mockApi({
    'GET /api/v1/auth/me': () => json(200, session),
    'GET /api/v1/tokens': () => json(200, { tokens }),
    'POST /api/v1/tokens': async (r) => {
      const b = await r.json()
      const t = { ...token, id: 't2', name: b.name, scopes: b.scopes }
      tokens = [...tokens, t]
      return json(201, { token: t, secret })
    },
    'DELETE /api/v1/tokens/t1': () => {
      tokens = tokens.filter((t) => t.id !== 't1')
      return json(204, null)
    },
  })
  const confirm = vi.spyOn(window, 'confirm').mockReturnValue(true)
  renderApp('/tokens')
  const user = userEvent.setup()

  await screen.findByRole('row', { name: /laptop/ })
  await user.type(screen.getByLabelText('Your password'), 'my password')
  await user.type(screen.getByLabelText('Name'), 'ci-upload')
  await user.click(screen.getByRole('checkbox', { name: /^ota:write/ }))
  await user.clear(screen.getByLabelText('Expires in (days)'))
  await user.type(screen.getByLabelText('Expires in (days)'), '30')
  await user.click(screen.getByRole('button', { name: 'Create token' }))

  const shown = await screen.findByRole('region', { name: 'New token' })
  expect(shown).toHaveTextContent(secret)
  expect(shown).toHaveTextContent('It is not shown again.')
  const post = calls.find((r) => r.method === 'POST')!
  expect(await post.json()).toEqual({ name: 'ci-upload', scopes: ['ota:write'], expires_in_days: 30, password: 'my password' })

  await user.click(screen.getByRole('button', { name: 'Done' }))
  expect(await screen.findByRole('row', { name: /ci-upload/ })).toBeInTheDocument()
  expect(document.body.innerHTML).not.toContain(secret)

  await user.click(screen.getByRole('button', { name: 'Revoke laptop' }))
  expect(confirm).toHaveBeenCalledWith('Revoke laptop? Programs that use it stop working.')
  await waitFor(() => expect(screen.queryByRole('row', { name: /laptop/ })).not.toBeInTheDocument())
})

it('asks for a scope before sending, for any role', async () => {
  const calls = mockApi({
    'GET /api/v1/auth/me': () => json(200, { ...session, user: { ...session.user, role: 'viewer' } }),
    'GET /api/v1/tokens': () => json(200, { tokens: [] }),
  })
  renderApp('/tokens')
  const user = userEvent.setup()
  expect(await screen.findByText('No tokens yet.')).toBeInTheDocument()
  expect(screen.getByText(/never does more than your role \(viewer\)/)).toBeInTheDocument()
  await user.type(screen.getByLabelText('Your password'), 'my password')
  await user.type(screen.getByLabelText('Name'), 'script')
  await user.click(screen.getByRole('button', { name: 'Create token' }))
  expect(screen.getByRole('alert')).toHaveTextContent('Pick at least one scope.')
  expect(calls.some((r) => r.method === 'POST')).toBe(false)
})
