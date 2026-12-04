import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, it, vi } from 'vitest'
import { meKey } from '@/api/auth'
import { json, mockApi, session } from '@/test/mockApi'
import { CreateOwnerPage, LoginPage } from './LoginPage'

function renderLogin() {
  const qc = new QueryClient()
  const onSignedIn = vi.fn()
  render(
    <QueryClientProvider client={qc}>
      <LoginPage onSignedIn={onSignedIn} />
    </QueryClientProvider>,
  )
  return { qc, onSignedIn, user: userEvent.setup() }
}

it('asks for a code when 2FA is on, then signs in', async () => {
  const calls = mockApi({
    'POST /api/v1/auth/login': async (req) => {
      const body = await req.json()
      return body.totp === '123456' ? json(200, session) : json(401, { code: 'totp_required', message: 'code required' })
    },
  })
  const { qc, onSignedIn, user } = renderLogin()
  await user.type(screen.getByLabelText('Email'), 'you@example.com')
  await user.type(screen.getByLabelText('Password'), 'pw')
  await user.click(screen.getByRole('button', { name: 'Sign in' }))
  await user.type(await screen.findByLabelText('Authenticator code'), '123456')
  await user.click(screen.getByRole('button', { name: 'Verify' }))
  await waitFor(() => expect(onSignedIn).toHaveBeenCalledOnce())
  expect(qc.getQueryData(meKey)).toEqual(session)
  expect(await calls[1].json()).toEqual({ email: 'you@example.com', password: 'pw', totp: '123456' })
})

it('shows a plain message for wrong credentials', async () => {
  mockApi({ 'POST /api/v1/auth/login': () => json(401, { code: 'invalid_credentials', message: 'invalid credentials' }) })
  const { onSignedIn, user } = renderLogin()
  await user.type(screen.getByLabelText('Email'), 'you@example.com')
  await user.type(screen.getByLabelText('Password'), 'nope')
  await user.click(screen.getByRole('button', { name: 'Sign in' }))
  expect(await screen.findByRole('alert')).toHaveTextContent('Wrong email, password or code.')
  expect(onSignedIn).not.toHaveBeenCalled()
})

it('creates the first account and signs it in', async () => {
  const calls = mockApi({ 'POST /api/v1/setup/owner': () => json(200, session) })
  const qc = new QueryClient()
  const onSignedIn = vi.fn()
  render(
    <QueryClientProvider client={qc}>
      <CreateOwnerPage onSignedIn={onSignedIn} />
    </QueryClientProvider>,
  )
  const user = userEvent.setup()
  await user.type(screen.getByLabelText('Email'), 'you@example.com')
  await user.type(screen.getByLabelText('Password (12 characters or more)'), 'long enough pw')
  await user.type(screen.getByLabelText('Password again'), 'long enough pw')
  await user.click(screen.getByRole('button', { name: 'Create account' }))
  await waitFor(() => expect(onSignedIn).toHaveBeenCalledOnce())
  expect(qc.getQueryData(meKey)).toEqual(session)
  expect(await calls[0].json()).toEqual({ email: 'you@example.com', password: 'long enough pw' })
})
