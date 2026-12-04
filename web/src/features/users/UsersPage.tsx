import { useMutation, useQueryClient, useSuspenseQuery } from '@tanstack/react-query'
import type { FormEvent } from 'react'
import { meKey, type Role } from '@/api/auth'
import { addUser, deleteUser, setUserRole, usersKey, usersQuery, type User } from '@/api/users'
import { hasRole, useSession } from '@/app/session'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardDescription, CardHeader, CardPanel, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { NativeSelect } from '@/components/ui/native-select'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { date } from '@/lib/format'
import { useConfirm } from '@/hooks/use-confirm'

const roles: Role[] = ['viewer', 'operator', 'admin']

export function UsersPage() {
  if (!hasRole(useSession(), 'admin')) {
    return (
      <Alert variant="warning">
        <AlertDescription>Only admins can manage users.</AlertDescription>
      </Alert>
    )
  }
  return <Users />
}

function Users() {
  const me = useSession()
  const orgId = me.user.org_id
  const qc = useQueryClient()
  const { data: users } = useSuspenseQuery(usersQuery(orgId))
  const refresh = () => qc.invalidateQueries({ queryKey: usersKey(orgId) })
  const change = useMutation({
    mutationFn: ({ id, role }: { id: string; role: Role }) => setUserRole(id, role),
    onSettled: (_u, _e, v) => {
      void refresh()
      // A transfer makes the caller an admin.
      if (v.role === 'owner') void qc.invalidateQueries({ queryKey: meKey })
    },
  })
  const confirm = useConfirm()
  const remove = useMutation({ mutationFn: deleteUser, onSettled: refresh })

  const pick = async (u: User, role: Role) => {
    if (role === 'owner' && !(await confirm.ask({ title: `Make ${u.email} the owner?`, description: 'You become an admin.', action: 'Make owner' }))) return
    change.mutate({ id: u.id, role })
  }
  const drop = async (u: User) => {
    if (await confirm.ask({ title: `Delete ${u.email}?`, description: 'Their sessions and API tokens end.', action: 'Delete', destructive: true })) remove.mutate(u.id)
  }
  // Only the owner can transfer ownership (4c3); the server checks every rule again.
  const options: Role[] = me.user.role === 'owner' ? [...roles, 'owner'] : roles
  const error = change.error ?? remove.error

  return (
    <div className="space-y-6">
      {confirm.dialog}
      <h1 className="font-medium text-2xl">Users</h1>
      <AddUser onAdded={refresh} />
      {error && (
        <Alert variant="error">
          <AlertDescription>{error.message}</AlertDescription>
        </Alert>
      )}
      <Card className="overflow-hidden py-0">
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>Email</TableHead>
              <TableHead>Role</TableHead>
              <TableHead>2FA</TableHead>
              <TableHead>Added</TableHead>
              <TableHead>
                <span className="sr-only">Actions</span>
              </TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {users.map((u) => {
              // Nobody acts on themselves, and the owner changes only by transfer.
              const fixed = u.id === me.user.id || u.role === 'owner'
              return (
                <TableRow key={u.id}>
                  <TableCell>{u.email}{u.id === me.user.id && ' (you)'}</TableCell>
                  <TableCell>
                    {fixed ? (
                      u.role
                    ) : (
                      <NativeSelect
                        aria-label={`Role of ${u.email}`}
                        value={u.role}
                        disabled={change.isPending}
                        onChange={(e) => pick(u, e.target.value as Role)}
                      >
                        {options.map((r) => (
                          <option key={r} value={r}>{r}</option>
                        ))}
                      </NativeSelect>
                    )}
                  </TableCell>
                  <TableCell>
                    <Badge variant={u.totp_enabled ? 'success' : 'secondary'}>{u.totp_enabled ? 'on' : 'off'}</Badge>
                  </TableCell>
                  <TableCell className="whitespace-nowrap">{date(u.created_at)}</TableCell>
                  <TableCell>
                    {!fixed && (
                      <Button variant="outline" size="sm" aria-label={`Delete ${u.email}`} onClick={() => drop(u)}>
                        Delete
                      </Button>
                    )}
                  </TableCell>
                </TableRow>
              )
            })}
          </TableBody>
        </Table>
      </Card>
    </div>
  )
}

function AddUser({ onAdded }: { onAdded: () => void }) {
  const add = useMutation({ mutationFn: addUser, onSuccess: onAdded })
  const submit = (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault()
    const form = e.currentTarget
    const d = new FormData(form)
    add.mutate(
      { email: String(d.get('email')), password: String(d.get('password')), role: d.get('role') as Role },
      { onSuccess: () => form.reset() },
    )
  }
  return (
    <section aria-labelledby="add-user">
      <Card>
        <CardHeader>
          {/* ponytail: no email invites (the server sends no mail). Add an invite link when mail exists. */}
          <CardTitle render={<h2 id="add-user" />}>Add user</CardTitle>
          <CardDescription>
            Give the new user this first password in private. They turn on two-factor sign-in under Settings.
          </CardDescription>
        </CardHeader>
        <CardPanel>
          <form onSubmit={submit} className="flex flex-wrap items-end gap-3">
            <div className="grid gap-1.5">
              <Label htmlFor="new-email">Email</Label>
              <Input id="new-email" name="email" type="email" required />
            </div>
            <div className="grid gap-1.5">
              <Label htmlFor="new-password">Password</Label>
              <Input id="new-password" name="password" type="password" autoComplete="new-password" required />
            </div>
            <div className="grid gap-1.5">
              <Label htmlFor="new-role">Role</Label>
              <NativeSelect id="new-role" name="role" defaultValue="viewer">
                {roles.map((r) => (
                  <option key={r} value={r}>{r}</option>
                ))}
              </NativeSelect>
            </div>
            <Button type="submit" disabled={add.isPending}>Add user</Button>
          </form>
          {add.isError && (
            <Alert variant="error" className="mt-4">
              <AlertDescription>{add.error.message}</AlertDescription>
            </Alert>
          )}
        </CardPanel>
      </Card>
    </section>
  )
}
