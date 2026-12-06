import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useBlocker, useNavigate } from '@tanstack/react-router'
import { EllipsisVertical, Globe } from 'lucide-react'
import { Badge } from '@/components/ui/badge'
import { useEffect, useRef, useState } from 'react'
import { panelKey, panelQuery, savePanel, type Panel, type PanelWidget } from '@/api/panels'
import { ApiError } from '@/api/client'
import { Button } from '@/components/ui/button'
import { Empty, EmptyHeader, EmptyTitle } from '@/components/ui/empty'
import { hasRole, useOrgId, useSession } from '@/app/session'
import { useConfirm } from '@/hooks/use-confirm'
import { useIsMobile } from '@/hooks/use-media-query'
import { useFollow } from '@/live/follow'
import { AddWidgetSheet } from './AddWidgetSheet'
import { PanelGrid } from './PanelGrid'
import { PanelSettings } from './PanelSettings'
import { useDraft } from './useDraft'
import { WidgetSettings } from './WidgetSettings'

/** PanelPage shows one panel; `edit` is the route's ?edit=1, which opens it in edit mode. */
export function PanelPage({ id, edit }: { id: string; edit?: boolean }) {
  const orgId = useOrgId()
  const q = useQuery(panelQuery(orgId, id))

  if (q.error instanceof ApiError && q.error.status === 404)
    return (
      <Empty>
        <EmptyHeader>
          <EmptyTitle>This panel was deleted</EmptyTitle>
        </EmptyHeader>
        <Link to="/devices">Go to Devices</Link>
      </Empty>
    )
  if (!q.data) return null
  // Keyed by id so opening another panel starts a fresh draft.
  return <PanelBody key={q.data.id} p={q.data} edit={!!edit} />
}

function PanelBody({ p, edit }: { p: Panel; edit: boolean }) {
  const orgId = useOrgId()
  const session = useSession()
  const qc = useQueryClient()
  const nav = useNavigate()
  const confirm = useConfirm()
  const mobile = useIsMobile()
  const canEdit = hasRole(session, 'operator') && !mobile
  const [editing, setEditing] = useState(edit && canEdit)
  const d = useDraft(p)
  const [errors, setErrors] = useState<Record<string, string>>({})
  const [adding, setAdding] = useState(false)
  const [settingsFor, setSettingsFor] = useState<string>()
  const [panelSettings, setPanelSettings] = useState(false)
  const [conflict, setConflict] = useState(false)
  const gone = useRef(false)

  // ?edit=1 follows the edit state, so leaving edit mode drops it (after render, when the blocker sees the new state).
  useEffect(() => {
    if (!editing && edit) void nav({ to: '/panels/$id', params: { id: p.id }, replace: true })
  }, [editing, edit, nav, p.id])

  // Leaving with unsaved changes asks first.
  useBlocker({
    shouldBlockFn: async () => editing && d.dirty && !gone.current && !(await confirm.ask({ title: 'Discard your changes?', action: 'Discard', destructive: true })),
    enableBeforeUnload: () => editing && d.dirty,
  })

  async function save(force = false): Promise<void> {
    try {
      const saved = await savePanel(p.id, { name: d.draft.name, icon: d.draft.icon, doc: d.draft.doc, version: d.version, force })
      qc.setQueryData(panelKey(orgId, p.id), saved)
      void qc.invalidateQueries({ queryKey: ['panels', orgId], exact: true }) // sidebar name and icon
      d.reset(saved)
      setErrors({})
      setConflict(false)
      setEditing(false)
    } catch (e) {
      if (e instanceof ApiError && e.status === 409) {
        setConflict(true) // the draft stays; the alert offers Overwrite or Load theirs
        return
      }
      if (e instanceof ApiError && e.status === 422) {
        const list = (e.details as { errors?: { widget?: string; message: string }[] } | undefined)?.errors ?? []
        const by: Record<string, string> = {}
        for (const x of list) by[x.widget ?? ''] = by[x.widget ?? ''] ? `${by[x.widget ?? '']}; ${x.message}` : x.message
        setErrors(by)
        return
      }
      setErrors({ '': 'Could not save. Your changes are kept; try again.' }) // network: stay in edit mode
    }
  }

  async function loadTheirs() {
    if (d.dirty && !(await confirm.ask({ title: 'Discard your changes?', action: 'Discard', destructive: true }))) return
    try {
      d.reset(await qc.fetchQuery({ ...panelQuery(orgId, p.id), staleTime: 0 }))
      setConflict(false)
      setErrors({})
    } catch {
      setErrors({ '': 'Could not load their version. Try again.' })
    }
  }

  async function cancel() {
    if (d.dirty && !(await confirm.ask({ title: 'Discard your changes?', action: 'Discard', destructive: true }))) return
    d.reset(p)
    setErrors({})
    setConflict(false)
    setEditing(false)
  }

  const widgets = editing ? d.draft.doc.widgets : p.doc.widgets
  // Editing follows the draft, so a telemetry widget just added is live before it is saved.
  useFollow(widgets.flatMap((w) => w.targets.filter((t) => t.telemetry && t.device).map((t) => t.device)))
  const chrome = (w: PanelWidget, body: React.ReactElement) => (
    <div className={`relative h-full ${errors[w.id] ? 'rounded-lg outline-2 outline-destructive' : ''}`}>
      {body}
      {errors[w.id] && <p className="absolute inset-x-0 bottom-0 bg-background/90 px-2 text-xs text-destructive">{errors[w.id]}</p>}
      <WidgetMenu w={w} d={d} onEdit={() => setSettingsFor(w.id)} />
    </div>
  )

  return (
    <div className="space-y-4">
      <header className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-2">
          <h1 className="text-xl font-semibold">{editing ? d.draft.name : p.name}</h1>
          {p.public && (
            <span role="img" aria-label="Public" title="Public link">
              <Globe aria-hidden className="size-4 text-muted-foreground" />
            </span>
          )}
          {p.public_controls && <Badge variant="warning">Public controls</Badge>}
        </div>
        {editing ? (
          <div className="flex gap-2">
            <Button variant="outline" onClick={() => setAdding(true)}>Add widget</Button>
            <Button variant="outline" onClick={() => setPanelSettings(true)}>Panel settings</Button>
            <Button variant="ghost" onClick={() => void cancel()}>Cancel</Button>
            <Button onClick={() => void save()}>Save</Button>
          </div>
        ) : (
          canEdit && <Button variant="outline" onClick={() => { d.reset(p); setEditing(true) }}>Edit</Button>
        )}
      </header>
      {editing && conflict && (
        <div role="alert" className="flex flex-wrap items-center gap-2 text-sm text-destructive">
          Someone else saved this panel
          <Button size="sm" variant="destructive" onClick={() => void save(true)}>Overwrite</Button>
          <Button size="sm" variant="outline" onClick={() => void loadTheirs()}>Load theirs</Button>
        </div>
      )}
      {errors[''] && <p role="alert" className="text-sm text-destructive">{errors['']}</p>}
      {widgets.length === 0 ? (
        <Empty>
          <EmptyHeader>
            <EmptyTitle>{hasRole(session, 'operator') ? 'No widgets yet' : 'Nothing here yet'}</EmptyTitle>
          </EmptyHeader>
        </Empty>
      ) : (
        <PanelGrid items={widgets} editing={editing} onLayout={d.layout} render={editing ? chrome : undefined} />
      )}
      {editing && (
        <>
          <AddWidgetSheet open={adding} onOpenChange={setAdding} onPick={(t) => d.add(t)} />
          <WidgetSettings widget={widgets.find((w) => w.id === settingsFor)} onClose={() => setSettingsFor(undefined)} update={d.update} />
          <PanelSettings id={p.id} open={panelSettings} onOpenChange={setPanelSettings} name={d.draft.name} icon={d.draft.icon} setMeta={d.setMeta} beforeLeave={() => { gone.current = true }} />
        </>
      )}
      {confirm.dialog}
    </div>
  )
}

/** WidgetMenu is the edit-mode menu on each widget: settings, duplicate, delete, nudge and size presets. */
function WidgetMenu({ w, d, onEdit }: { w: PanelWidget; d: ReturnType<typeof useDraft>; onEdit: () => void }) {
  const [open, setOpen] = useState(false)
  const item = (label: string, f: () => void, close = true) => (
    <Button key={label} variant="ghost" size="sm" className="justify-start" onClick={() => { f(); if (close) setOpen(false) }}>{label}</Button>
  )
  return (
    <div className="absolute right-1 top-1 z-10">
      <Button variant="ghost" size="icon" aria-label="Widget menu" aria-expanded={open} onClick={() => setOpen(!open)}><EllipsisVertical /></Button>
      {open && (
        <div role="menu" className="absolute right-0 flex w-32 flex-col rounded-lg border bg-popover p-1 shadow-md">
          {item('Edit', onEdit)}
          {item('Duplicate', () => d.duplicate(w.id))}
          {item('Delete', () => d.remove(w.id))}
          {item('Move up', () => d.move(w.id, 0, -1), false)}
          {item('Move down', () => d.move(w.id, 0, 1), false)}
          {item('Move left', () => d.move(w.id, -1, 0), false)}
          {item('Move right', () => d.move(w.id, 1, 0), false)}
          {(['S', 'M', 'L', 'Wide'] as const).map((s) => item(`Size ${s}`, () => d.size(w.id, s)))}
        </div>
      )}
    </div>
  )
}
