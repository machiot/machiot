import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { devicesQuery } from '@/api/devices'
import {
  panelKey, panelQuery, panelsKey, putSharing, regenerateLink, sharingKey, sharingQuery,
  type PanelSharing, type PanelWidget, type SharingBody,
} from '@/api/panels'
import { useOrgId } from '@/app/session'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { NativeSelect } from '@/components/ui/native-select'
import { Switch } from '@/components/ui/switch'
import { useConfirm } from '@/hooks/use-confirm'
import { specs } from './widgets/registry'

type Level = PanelSharing['display']
const levels: [Level, string][] = [['everyone', 'Everyone'], ['password', 'Password'], ['hidden', 'Hidden']]

/** operated lists every target a visitor could operate, as "dev_a pin 4, dev_b PWM 5". */
export function operated(widgets: PanelWidget[], name: (id: string) => string): string {
  const all = widgets
    .filter((w) => specs[w.type]?.kind === 'control')
    .flatMap((w) => w.targets.map((t) => (t.pin != null ? `${name(t.device)} ${t.pwm ? 'PWM' : 'pin'} ${t.pin}` : `${name(t.device)} ${t.param}`)))
  return [...new Set(all)].join(', ')
}

/** SharingSettings is the panel's public link (admin+). Changes apply at once, not on Save, to the saved panel. */
export function SharingSettings({ id }: { id: string }) {
  const orgId = useOrgId()
  const qc = useQueryClient()
  const confirm = useConfirm()
  const s = useQuery(sharingQuery(orgId, id)).data
  const saved = useQuery(panelQuery(orgId, id)).data
  const devices = useQuery(devicesQuery(orgId))
  const [password, setPassword] = useState('')
  const [error, setError] = useState<string>()
  const [copied, setCopied] = useState(false)
  const [busy, setBusy] = useState(false)
  if (!s || !saved || devices.isPending) return null
  const url = `${location.origin}/p/${s.token}`
  const name = (d: string) => devices.data?.find((x) => x.id === d)?.name ?? d

  async function run(f: () => Promise<PanelSharing>): Promise<boolean> {
    setBusy(true)
    try {
      setError(undefined)
      qc.setQueryData(sharingKey(orgId, id), await f())
      void qc.invalidateQueries({ queryKey: panelsKey(orgId), exact: true }) // sidebar badges
      void qc.invalidateQueries({ queryKey: panelKey(orgId, id), exact: true }) // header badges
      return true
    } catch (e) {
      setError(e instanceof Error ? e.message : 'Could not change sharing')
      return false
    } finally {
      setBusy(false)
    }
  }

  // clamp keeps a stored level the server cap has since lowered from being re-sent (and rejected).
  const clamp = (k: 'display' | 'controls'): Level => (s.cap === 'off' || (k === 'controls' && s.cap === 'view') ? 'hidden' : s[k])

  async function save(next: Partial<SharingBody>): Promise<boolean> {
    const body: SharingBody = { link: s!.link, display: clamp('display'), controls: clamp('controls'), ...next }
    if (body.link && body.display === 'hidden' && body.controls === 'hidden') {
      if (!(await confirm.ask({ title: 'Nothing is shared', description: 'Display and control widgets are both Hidden. Turn the public link off?', action: 'Turn link off' }))) return false
      body.link = false
    }
    if (body.link && body.controls === 'everyone' && !(s!.link && s!.controls === 'everyone')) {
      const list = operated(saved!.doc.widgets, name)
      if (list && !(await confirm.ask({ title: 'Make controls public?', description: `Anyone with this link can operate: ${list}`, action: 'Make public', destructive: true }))) return false
    }
    return run(() => putSharing(id, body))
  }

  async function regenerate() {
    if (await confirm.ask({ title: 'Regenerate the link?', description: 'The current link and every unlocked visitor stop working at once.', action: 'Regenerate' })) {
      setCopied(false)
      await run(() => regenerateLink(id))
    }
  }

  const disabled = (k: 'display' | 'controls', v: Level) =>
    v !== 'hidden' && (s.cap === 'off' || (k === 'controls' && s.cap === 'view') || (v === 'password' && !s.has_password))

  return (
    <fieldset className="space-y-3 border-t pt-4">
      <legend className="text-sm font-medium">Sharing</legend>
      <div className="flex items-center gap-2">
        <Switch aria-label="Public link" checked={s.link} disabled={busy || (s.cap === 'off' && !s.link)}
          onCheckedChange={(link) => void save(link && clamp('display') === 'hidden' && clamp('controls') === 'hidden' ? { link, display: s.cap === 'off' ? 'hidden' : 'everyone' } : { link })} />
        <span className="text-sm">Public link</span>
      </div>
      {s.cap === 'off' && <p className="text-xs text-muted-foreground">Public links are off on this server (panels.public_sharing).</p>}
      {s.link && (
        <div className="flex gap-2">
          <Input readOnly aria-label="Public link URL" value={url} />
          <Button variant="outline" onClick={() => void navigator.clipboard?.writeText(url).then(() => setCopied(true), () => undefined)}>{copied ? 'Copied' : 'Copy'}</Button>
          <Button variant="outline" disabled={busy} onClick={() => void regenerate()}>Regenerate</Button>
        </div>
      )}
      <div className="space-y-1">
        <Label htmlFor="share-password">Password</Label>
        <div className="flex gap-2">
          <Input id="share-password" type="password" autoComplete="new-password" value={password} onChange={(e) => setPassword(e.target.value)} />
          <Button variant="outline" disabled={busy || password.length < 12} onClick={() => void save({ password }).then((ok) => ok && setPassword(''))}>Set password</Button>
          {s.has_password && <Button variant="ghost" disabled={busy} onClick={() => void save({ password: '' })}>Remove</Button>}
        </div>
        <p className="text-xs text-muted-foreground">
          {s.has_password ? 'A password is set. ' : ''}At least 12 characters. Changing it signs out everyone who unlocked.
        </p>
      </div>
      {(['display', 'controls'] as const).map((k) => (
        <div key={k} className="space-y-1">
          <Label htmlFor={`share-${k}`}>{k === 'display' ? 'Display widgets' : 'Control widgets'}</Label>
          <NativeSelect id={`share-${k}`} value={clamp(k)} disabled={busy} onChange={(e) => void save({ [k]: e.target.value as Level })}>
            {levels.map(([v, l]) => <option key={v} value={v} disabled={disabled(k, v)}>{l}</option>)}
          </NativeSelect>
        </div>
      ))}
      {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
      {confirm.dialog}
    </fieldset>
  )
}
