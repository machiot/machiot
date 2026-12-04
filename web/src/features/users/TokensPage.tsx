import { useMutation, useQueryClient, useSuspenseQuery } from '@tanstack/react-query'
import { KeyRound } from 'lucide-react'
import { useState, type FormEvent } from 'react'
import { createToken, revokeToken, scopes, tokensKey, tokensQuery, type Token } from '@/api/users'
import { useSession } from '@/app/session'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Card, CardHeader, CardPanel, CardTitle } from '@/components/ui/card'
import { Checkbox } from '@/components/ui/checkbox'
import { Empty, EmptyHeader, EmptyMedia, EmptyTitle } from '@/components/ui/empty'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { date, When } from '@/lib/format'
import { useConfirm } from '@/hooks/use-confirm'

const day = (s: string | null) => (s ? date(s) : 'never')

export function TokensPage() {
  const session = useSession()
  const orgId = session.user.org_id
  const qc = useQueryClient()
  const { data: tokens } = useSuspenseQuery(tokensQuery(orgId))
  const refresh = () => qc.invalidateQueries({ queryKey: tokensKey(orgId) })
  // The secret lives only in this result. reset() on Done clears it; gcTime 0 drops it when the page unmounts.
  const create = useMutation({ mutationFn: createToken, onSuccess: refresh, gcTime: 0 })
  const confirm = useConfirm()
  const revoke = useMutation({ mutationFn: revokeToken, onSettled: refresh })
  const [noScope, setNoScope] = useState(false)

  const submit = (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault()
    const d = new FormData(e.currentTarget)
    const picked = d.getAll('scope').map(String)
    setNoScope(picked.length === 0)
    if (picked.length === 0) return
    create.mutate({
      name: String(d.get('name')).trim(),
      scopes: picked,
      expires_in_days: Number(d.get('days')),
      password: String(d.get('password')),
    })
  }
  const drop = async (t: Token) => {
    if (await confirm.ask({ title: `Revoke ${t.name}?`, description: 'Programs that use it stop working.', action: 'Revoke', destructive: true })) revoke.mutate(t.id)
  }
  const made = create.data
  const error = noScope ? 'Pick at least one scope.' : (create.error ?? revoke.error)?.message

  return (
    <div className="space-y-6">
      {confirm.dialog}
      <div>
        <h1 className="font-medium text-2xl">API tokens</h1>
        <p className="text-muted-foreground text-sm">
          A token lets a script or CI job call the API as you. It never does more than your role ({session.user.role})
          allows, and it expires.
        </p>
      </div>
      {made && (
        <section aria-labelledby="new-token">
          <Alert variant="success">
            <AlertTitle id="new-token">New token</AlertTitle>
            <AlertDescription>
              <p>Copy the token for <strong>{made.token.name}</strong> now. It is not shown again.</p>
              <div className="flex flex-wrap items-center gap-2">
                <code className="break-all rounded bg-muted px-2 py-1">{made.secret}</code>
                <Button size="sm" variant="outline" onClick={() => void navigator.clipboard.writeText(made.secret)}>
                  Copy
                </Button>
              </div>
              <Button className="self-start" onClick={() => create.reset()}>Done</Button>
            </AlertDescription>
          </Alert>
        </section>
      )}
      {!made && (
        <Card>
          <CardHeader>
            <CardTitle render={<h2 id="create-token" />}>Create token</CardTitle>
          </CardHeader>
          <CardPanel>
            <form onSubmit={submit} aria-labelledby="create-token" className="space-y-4">
              <div className="grid max-w-sm gap-1.5">
                <Label htmlFor="token-name">Name</Label>
                <Input id="token-name" name="name" maxLength={100} required />
              </div>
              <fieldset className="space-y-2 text-sm">
                <legend className="font-medium">Scopes</legend>
                {scopes.map((s) => (
                  <label key={s.id} className="flex items-center gap-2">
                    <Checkbox name="scope" value={s.id} />
                    <span>
                      <code>{s.id}</code>: {s.text}
                    </span>
                  </label>
                ))}
              </fieldset>
              <div className="grid max-w-[10rem] gap-1.5">
                <Label htmlFor="token-days">Expires in (days)</Label>
                <Input id="token-days" name="days" type="number" min={1} max={365} defaultValue={90} required />
              </div>
              <div className="grid max-w-sm gap-1.5">
                <Label htmlFor="token-password">Your password</Label>
                <Input id="token-password" name="password" type="password" autoComplete="current-password" required aria-describedby="token-password-help" />
                <p id="token-password-help" className="text-muted-foreground text-sm">Needed to confirm it is you.</p>
              </div>
              <Button type="submit" disabled={create.isPending}>Create token</Button>
            </form>
          </CardPanel>
        </Card>
      )}
      {error && (
        <Alert variant="error">
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      )}
      {tokens.length === 0 ? (
        <Empty className="rounded-xl border border-dashed">
          <EmptyHeader>
            <EmptyMedia variant="icon"><KeyRound /></EmptyMedia>
            <EmptyTitle>No tokens yet</EmptyTitle>
          </EmptyHeader>
        </Empty>
      ) : (
        <Card className="overflow-hidden py-0">
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>Name</TableHead>
                <TableHead>Scopes</TableHead>
                <TableHead>Expires</TableHead>
                <TableHead>Last used</TableHead>
                <TableHead>Created</TableHead>
                <TableHead>
                  <span className="sr-only">Actions</span>
                </TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {tokens.map((t) => (
                <TableRow key={t.id}>
                  <TableCell>{t.name}</TableCell>
                  <TableCell>{t.scopes.join(', ')}</TableCell>
                  <TableCell className="whitespace-nowrap">{t.expires_at ? <When at={t.expires_at} /> : 'never'}</TableCell>
                  <TableCell className="whitespace-nowrap">{t.last_used_at ? <When at={t.last_used_at} /> : 'never'}</TableCell>
                  <TableCell className="whitespace-nowrap">{day(t.created_at)}</TableCell>
                  <TableCell>
                    <Button variant="outline" size="sm" aria-label={`Revoke ${t.name}`} onClick={() => drop(t)}>
                      Revoke
                    </Button>
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </Card>
      )}
    </div>
  )
}
