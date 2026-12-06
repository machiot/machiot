import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { ApiError } from '@/api/client'
import type { PanelWidget } from '@/api/panels'
import { publicPanelKey, publicPanelQuery, unlockPanel } from '@/api/publicPanels'
import { Button } from '@/components/ui/button'
import { Empty, EmptyHeader, EmptyTitle } from '@/components/ui/empty'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { PanelGrid } from './PanelGrid'
import { PublicWidgetView } from './PublicWidget'
import { usePublicLive } from './usePublicLive'

/** PublicPanelPage is a shared panel for visitors: no sign-in, only the widgets the link allows. */
export function PublicPanelPage({ token }: { token: string }) {
  const q = useQuery(publicPanelQuery(token))
  const live = usePublicLive(token, q.isSuccess)
  if (q.isPending) return <p className="p-4 text-sm text-muted-foreground">Loading…</p>
  if (q.isError) {
    const gone = q.error instanceof ApiError && q.error.status === 404
    return (
      <Empty className="p-8">
        <EmptyHeader><EmptyTitle>{gone ? 'This link no longer works' : 'Could not load this panel'}</EmptyTitle></EmptyHeader>
      </Empty>
    )
  }
  const p = q.data
  // PanelGrid lays out by id, type and layout only; view draws each widget from its public form.
  const items: PanelWidget[] = p.widgets.map((w) => ({ id: w.id, type: w.type, title: w.title, layout: w.layout, targets: [] }))
  const byId = new Map(p.widgets.map((w) => [w.id, w]))
  return (
    <main className="mx-auto max-w-7xl space-y-4 p-4">
      <h1 className="text-xl font-semibold">{p.name}</h1>
      {p.locked && <UnlockForm token={token} onUnlocked={live.reconnect} />}
      <PanelGrid items={items} editing={false} view={(w) => <PublicWidgetView token={token} widget={byId.get(w.id)!} values={live.values} />} />
    </main>
  )
}

function UnlockForm({ token, onUnlocked }: { token: string; onUnlocked: () => void }) {
  const qc = useQueryClient()
  const [pw, setPw] = useState('')
  const [error, setError] = useState<string>()
  const [busy, setBusy] = useState(false)
  async function submit(e: React.FormEvent) {
    e.preventDefault()
    setBusy(true)
    setError(undefined)
    try {
      await unlockPanel(token, pw)
      await qc.invalidateQueries({ queryKey: publicPanelKey(token) })
      onUnlocked()
    } catch (err) {
      // The server's text: "Wrong password", or "Too many attempts, try again in N minutes".
      setError(err instanceof ApiError ? err.message : 'Could not unlock')
    } finally {
      setBusy(false)
    }
  }
  return (
    <form onSubmit={(e) => void submit(e)} className="flex max-w-md flex-wrap items-end gap-2 rounded-lg border p-3">
      <div className="flex-1 space-y-1">
        <Label htmlFor="unlock-password">Some widgets need the password</Label>
        <Input id="unlock-password" type="password" autoComplete="current-password" value={pw} onChange={(e) => setPw(e.target.value)} />
      </div>
      <Button type="submit" disabled={busy || !pw}>Unlock</Button>
      {error && <p role="alert" className="w-full text-sm text-destructive">{error}</p>}
    </form>
  )
}
