import { Plus } from 'lucide-react'
import type { PanelWidget } from '@/api/panels'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { NativeSelect } from '@/components/ui/native-select'
import { Sheet, SheetHeader, SheetPanel, SheetPopup, SheetTitle } from '@/components/ui/sheet'
import { Switch } from '@/components/ui/switch'
import { sourceOf, type WidgetType } from './doc'
import { TargetPicker } from './TargetPicker'
import { specs } from './widgets/registry'

const optionsFor: Record<WidgetType, string[]> = {
  value: ['unit', 'decimals'], gauge: ['unit', 'min', 'max'], led: [], chart: ['range'], status: [],
  switch: ['confirm'], button: ['label', 'confirm', 'momentary'], slider: ['step', 'confirm'], number: ['confirm'], text: ['body'],
}
const numeric = ['decimals', 'min', 'max', 'step']
const flags = ['confirm', 'momentary']
const ranges = ['15m', '1h', '6h', '24h', '7d']

/** WidgetSettings edits one widget's title, targets and options; every change lands in the draft, so the widget redraws live. */
export function WidgetSettings({ widget, onClose, update }: {
  widget?: PanelWidget; onClose: () => void; update: (id: string, patch: Partial<PanelWidget>) => void
}) {
  const w = widget
  const spec = w && specs[w.type]
  const setOpt = (k: string, v: unknown) => {
    if (!w) return
    const o = { ...(w.options as Record<string, unknown> | undefined) }
    if (v === '' || v === undefined) delete o[k]
    else o[k] = v
    // A confirm dialog's blur would turn a momentary press into a pulse, so the two don't mix.
    if (k === 'momentary' && v) delete o.confirm
    update(w.id, { options: o })
  }
  const val = (k: string) => (w?.options as Record<string, unknown> | undefined)?.[k]
  const setTarget = (i: number, t: PanelWidget['targets'][number]) => w && update(w.id, { targets: w.targets.map((x, j) => (j === i ? t : x)) })
  return (
    <Sheet open={!!w} onOpenChange={(o) => !o && onClose()}>
      <SheetPopup>
        <SheetHeader><SheetTitle>Widget settings</SheetTitle></SheetHeader>
        {w && spec && (
          <SheetPanel className="space-y-4">
            <div className="space-y-1">
              <Label htmlFor="widget-title">Title</Label>
              <Input id="widget-title" maxLength={64} value={w.title} onChange={(e) => update(w.id, { title: e.target.value })} />
            </div>
            {spec.max > 0 && (
              <div className="space-y-2">
                {w.targets.map((t, i) => (
                  <div key={i} className="space-y-1">
                    <TargetPicker type={w.type} value={t} onChange={(n) => setTarget(i, n)} onRemove={() => update(w.id, { targets: w.targets.filter((_, j) => j !== i) })} />
                    {w.type === 'button' && (
                      <div className="flex items-center gap-2">
                        <Label htmlFor={`value-${i}`}>Value</Label>
                        <Input id={`value-${i}`} type="number" className="w-24" value={t.value ?? ''}
                          onChange={(e) => setTarget(i, { ...t, value: e.target.value === '' ? undefined : Number(e.target.value) })} />
                        {sourceOf(t) === 'pin' && (
                          <label className="flex items-center gap-2 text-sm">
                            <Switch checked={!!t.pwm} onCheckedChange={(c) => setTarget(i, { ...t, pwm: c })} aria-label="PWM" />
                            PWM
                          </label>
                        )}
                      </div>
                    )}
                  </div>
                ))}
                {w.targets.length < spec.max && (
                  <Button variant="outline" size="sm" onClick={() => update(w.id, { targets: [...w.targets, { device: '' }] })}><Plus /> Add device</Button>
                )}
              </div>
            )}
            {optionsFor[w.type].filter((k) => !(k === 'confirm' && val('momentary'))).map((k) => {
              const id = `opt-${k}`
              if (flags.includes(k))
                return (
                  <label key={k} className="flex items-center gap-2 text-sm capitalize">
                    <Switch checked={!!val(k)} onCheckedChange={(c) => setOpt(k, c || undefined)} aria-label={k} />
                    {k}
                  </label>
                )
              return (
                <div key={k} className="space-y-1">
                  <Label htmlFor={id} className="capitalize">{k}</Label>
                  {k === 'range' ? (
                    <NativeSelect id={id} value={(val(k) as string) ?? '1h'} onChange={(e) => setOpt(k, e.target.value)}>
                      {ranges.map((r) => <option key={r} value={r}>{r}</option>)}
                    </NativeSelect>
                  ) : (
                    <Input id={id} type={numeric.includes(k) ? 'number' : 'text'} value={(val(k) as string | number | undefined) ?? ''}
                      onChange={(e) => setOpt(k, numeric.includes(k) && e.target.value !== '' ? Number(e.target.value) : e.target.value)} />
                  )}
                </div>
              )
            })}
          </SheetPanel>
        )}
      </SheetPopup>
    </Sheet>
  )
}
