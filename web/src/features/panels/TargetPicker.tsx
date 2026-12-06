import { useQuery } from '@tanstack/react-query'
import { X } from 'lucide-react'
import { useState } from 'react'
import { capsOf, devicesQuery } from '@/api/devices'
import { loopQuery } from '@/api/loop'
import type { PanelTarget } from '@/api/panels'
import { pinsQuery } from '@/api/pins'
import { telemetryKeysQuery } from '@/api/telemetry'
import { useOrgId } from '@/app/session'
import { Button } from '@/components/ui/button'
import { NativeSelect } from '@/components/ui/native-select'
import { sourceOf, type SourceKind, type WidgetType } from './doc'
import { isLoopInput, pinProblem } from './useTargetStatus'
import { specs } from './widgets/registry'

/** TargetPicker edits one target: device, then a source the widget type accepts. Unusable pins are greyed with the reason. */
export function TargetPicker({ type, value, onChange, onRemove }: {
  type: WidgetType; value: PanelTarget; onChange: (t: PanelTarget) => void; onRemove: () => void
}) {
  const orgId = useOrgId()
  const devices = useQuery(devicesQuery(orgId)).data ?? []
  const kinds = specs[type].sources
  // A fresh source ({telemetry: ''}) has no kind yet, so the choice is remembered here until a value is set.
  const [picked, setPicked] = useState<SourceKind>()
  const kind = sourceOf(value) ?? picked ?? kinds[0]
  const pins = useQuery({ ...pinsQuery(orgId, value.device), enabled: !!value.device && kind === 'pin' }).data ?? []
  const keys = useQuery({ ...telemetryKeysQuery(orgId, value.device), enabled: !!value.device && kind === 'telemetry' }).data ?? []
  const loop = useQuery({ ...loopQuery(orgId, value.device), enabled: !!value.device && (kind === 'param' || kind === 'pin') }).data
  const dev = devices.find((d) => d.id === value.device)
  const control = specs[type].kind === 'control'
  const set = (k: SourceKind, v: unknown): PanelTarget => ({
    device: value.device, value: value.value, ...(k === 'pin' && value.pwm ? { pwm: true } : {}),
    ...(k === 'pin' ? { pin: v as number } : k === 'telemetry' ? { telemetry: v as string } : k === 'param' ? { param: v as string } : { [k]: true }),
  })
  return (
    <fieldset className="grid grid-cols-[1fr_1fr_auto] gap-2" aria-label="Target">
      <NativeSelect aria-label="Device" value={value.device} onChange={(e) => {
        // The old device's pin, key or name means nothing on the new one; keep only the source kind.
        setPicked(kind)
        onChange({ device: e.target.value, value: value.value, ...(kind === 'pin' && value.pwm ? { pwm: true } : {}), ...(sourceOf(value) === 'presence' || sourceOf(value) === 'loop' ? { [kind]: true } : {}) })
      }}>
        <option value="">Device…</option>
        {devices.map((d) => <option key={d.id} value={d.id}>{d.name}</option>)}
      </NativeSelect>
      {kinds.length > 1 && (
        <NativeSelect aria-label="Source" value={kind} onChange={(e) => {
          const k = e.target.value as SourceKind
          setPicked(k)
          onChange(set(k, k === 'pin' ? undefined : ''))
        }}>
          {kinds.map((k) => <option key={k} value={k}>{k}</option>)}
        </NativeSelect>
      )}
      {kind === 'pin' && (
        <NativeSelect aria-label="Pin" value={value.pin ?? ''} onChange={(e) => onChange(set('pin', Number(e.target.value)))}>
          <option value="" disabled>Pin…</option>
          {pins.map((p) => {
            const input = !!dev && isLoopInput(capsOf(dev), loop, p.pin)
            const why = input ? ' (loop input)' : control && dev && !capsOf(dev).includes('gpio') ? ' (loop build)'
              : control && pinProblem(type, value, p.reported_mode) ? ` (${p.reported_mode || 'unset'}, set it on the Pins tab)` : ''
            return <option key={p.pin} value={p.pin} disabled={(!!why && !input) || !!p.reserved}>{`GPIO${p.pin}${why}${p.reserved ? ` (${p.reserved})` : ''}`}</option>
          })}
        </NativeSelect>
      )}
      {kind === 'telemetry' && (
        <NativeSelect aria-label="Key" value={value.telemetry ?? ''} onChange={(e) => onChange(set('telemetry', e.target.value))}>
          <option value="">Key…</option>
          {keys.map((k) => <option key={k} value={k}>{k}</option>)}
        </NativeSelect>
      )}
      {kind === 'param' && (
        <NativeSelect aria-label="Param" value={value.param ?? ''} onChange={(e) => onChange(set('param', e.target.value))}>
          <option value="">Param…</option>
          {(loop?.params ?? []).map((p) => <option key={p.name} value={p.name}>{p.name}</option>)}
        </NativeSelect>
      )}
      {(kind === 'presence' || kind === 'loop') && (
        <Button variant="outline" size="sm" aria-pressed={sourceOf(value) === kind} onClick={() => onChange(set(kind, true))}>{kind}</Button>
      )}
      <Button variant="ghost" size="icon" aria-label="Remove target" onClick={onRemove}><X /></Button>
    </fieldset>
  )
}
