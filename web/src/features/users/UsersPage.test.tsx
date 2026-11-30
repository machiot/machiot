import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it, vi } from 'vitest'
import type { User } from '@/api/users'
import { json, member, mockApi, session } from '@/test/mockApi'
import { renderApp } from '@/test/render'

afterEach(() => vi.restoreAllMocks())

it('adds a user, changes a role, asks before a transfer and deletes after a confirm', async () => {
  let users: User[] = [session.user, member]
  const calls = mockApi({
    'GET /api/v1/auth/me': () => json(200, session),
    'GET /api/v1/users': () => json(200, { users }),
    'POST /api/v1/users': async (r) => {
      const b = await r.json()
      const u = { ...member, id: 'u3', email: b.email, role: b.role }
      users = [...users, u]
      return json(201, u)
    },
    'PATCH /api/v1/users/u2': async (r) => {
      const { role } = await r.json()
      users = users.map((u) => (u.id === 'u2' ? { ...u, role } : u))
      return json(200, users[1])
    },
    'DELETE /api/v1/users/u3': () => {
      users = users.filter((u) => u.id !== 'u3')
      return json(204, null)
    },
  })
  const confirm = vi.spyOn(window, 'confirm').mockReturnValue(true)
  renderApp('/users')
  const user = userEvent.setup()

  await screen.findByRole('row', { name: /ops@example.com/ })
  expect(screen.getByRole('row', { name: /you@example.com \(you\)/ })).toBeInTheDocument()
  expect(screen.queryByLabelText('Role of you@example.com')).not.toBeInTheDocument()
  expect(screen.getByRole('link', { name: 'Users' })).toBeInTheDocument()

  await user.type(screen.getByLabelText('Email'), 'new@example.com')
  await user.type(screen.getByLabelText('Password'), 'a long first password')
  await user.selectOptions(screen.getByLabelText('Role'), 'operator')
  await user.click(screen.getByRole('button', { name: 'Add user' }))
  await screen.findByRole('row', { name: /new@example.com/ })
  const post = calls.find((r) => r.method === 'POST')!
  expect(await post.json()).toEqual({ email: 'new@example.com', password: 'a long first password', role: 'operator' })
  expect(screen.getByLabelText('Email')).toHaveValue('')

  await user.selectOptions(screen.getByLabelText('Role of ops@example.com'), 'admin')
  await waitFor(() => expect(screen.getByLabelText('Role of ops@example.com')).toHaveValue('admin'))

  confirm.mockReturnValueOnce(false)
  await user.selectOptions(screen.getByLabelText('Role of ops@example.com'), 'owner')
  expect(confirm).toHaveBeenCalledWith('Make ops@example.com the owner? You become an admin.')
  expect(calls.filter((r) => r.method === 'PATCH')).toHaveLength(1)

  await user.click(screen.getByRole('button', { name: 'Delete new@example.com' }))
  expect(confirm).toHaveBeenCalledWith('Delete new@example.com? Their sessions and API tokens end.')
  await waitFor(() => expect(screen.queryByRole('row', { name: /new@example.com/ })).not.toBeInTheDocument())
})

it('keeps the page and its nav item from non-admins', async () => {
  const calls = mockApi({
    'GET /api/v1/auth/me': () => json(200, { ...session, user: { ...session.user, role: 'operator' } }),
  })
  renderApp('/users')
  expect(await screen.findByText('Only admins can manage users.')).toBeInTheDocument()
  expect(screen.queryByRole('link', { name: 'Users' })).not.toBeInTheDocument()
  expect(calls.some((r) => r.url.endsWith('/api/v1/users'))).toBe(false)
})
