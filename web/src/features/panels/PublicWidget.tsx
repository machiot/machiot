import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useRef, useState, type KeyboardEvent, type PointerEvent } from 'react'
import { ApiError } from '@/api/client'
import { actWidget, publicPanelKey, publicSeriesQuery, type PublicWidget } from '@/api/publicPanels'
import { LineChart } from '@/components/LineChart'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Slider } from '@/components/ui/slider'
import { Switch as Toggle } from '@/components/ui/switch'
import { useConfirm } from '@/hooks/use-confirm'
import type { LiveValues } from './usePublicLive'
import { WidgetFrame } from './WidgetFrame'
import { ranges } from './widgets/Chart'
import { opt } from './widgets/types'

type Props = { token: string; widget: PublicWidget; values: LiveValues }

const fmt = (w: PublicWidget, v: number | null | undefined) => (v == null ? '—' : `${v.toFixed(opt(w, 'decimals', 1))} ${opt(w, 'unit', '')}`.trim())

function Value({ widget, values }: Props) {
  return (
    <WidgetFrame widget={widget}>
      <ul className="space-y-1 text-sm">
        {widget.targets.map((t) => (
          <li key={t.ref} className="flex justify-between gap-2">
            <span className="truncate text-muted-foreground">{t.label}</span>
            <span className="tabular-nums">{values[t.ref]?.online === false ? 'offline' : fmt(widget, values[t.ref]?.v)}</span>
          </li>
        ))}
      </ul>
    </WidgetFrame>
  )
}

/** Lamp is led and status: on is 1 (pin high, online, loop running). */
function Lamp({ widget, values }: Props) {
  const words = widget.type === 'status' ? ['Online', 'Offline'] : ['on', 'off']
  return (
    <WidgetFrame widget={widget}>
      <ul className="space-y-1 text-sm">
        {widget.targets.map((t) => {
          const on = values[t.ref]?.v === 1
          return (
            <li key={t.ref} className="flex items-center gap-2">
              <span aria-hidden className={`size-3 rounded-full ${on ? 'bg-success' : 'bg-muted'}`} />
              <span className="truncate">{t.label}</span>
              <span className="ml-auto text-muted-foreground">{on ? words[0] : words[1]}</span>
            </li>
          )
        })}
      </ul>
    </WidgetFrame>
  )
}

function Gauge({ widget, values }: Props) {
  const min = opt(widget, 'min', 0)
  const max = opt(widget, 'max', 100)
  return (
    <WidgetFrame widget={widget}>
      <ul className="space-y-2 text-sm">
        {widget.targets.map((t) => (
          <li key={t.ref}>
            <div className="flex justify-between gap-2">
              <span className="truncate text-muted-foreground">{t.label}</span>
              <span className="tabular-nums">{fmt(widget, values[t.ref]?.v)}</span>
            </div>
            <meter className="w-full" aria-label={t.label} min={min} max={max} value={values[t.ref]?.v ?? min} />
          </li>
        ))}
      </ul>
    </WidgetFrame>
  )
}

function Chart({ token, widget }: Props) {
  const range = ranges[opt(widget, 'range', '1h')] ?? 3600
  const series = (useQuery(publicSeriesQuery(token, widget.id)).data ?? []).map((s) => {
    const label = widget.targets.find((t) => t.ref === s.ref)?.label ?? s.ref
    return { key: label, name: label, points: s.points }
  })
  const now = Date.now()
  return (
    <WidgetFrame widget={widget}>
      <LineChart label={widget.title || 'Chart'} series={series} from={now - range * 1000} to={now} />
    </WidgetFrame>
  )
}

function Text({ widget }: Props) {
  return (
    <WidgetFrame widget={widget}>
      <p className="whitespace-pre-wrap text-sm">{opt(widget, 'body', '')}</p>
    </WidgetFrame>
  )
}

/** useAct sends through the act endpoint, honouring the widget's confirm option; failures show per target label. */
function useAct(token: string, widget: PublicWidget) {
  const confirm = useConfirm()
  const qc = useQueryClient()
  const [error, setError] = useState<string>()
  const [busy, setBusy] = useState(false)
  async function act(body: { value?: number; release?: boolean }): Promise<boolean> {
    if (!body.release && opt(widget, 'confirm', false) && !(await confirm.ask({ title: `Send to ${widget.title || widget.type}?`, action: 'Send' }))) return false
    try {
      setError(undefined)
      setBusy(true)
      const res = await actWidget(token, widget.id, body)
      if (res.failed.length) setError(res.failed.map((f) => `${widget.targets.find((t) => t.ref === f.ref)?.label ?? f.ref}: ${f.message}`).join('; '))
      return true
    } catch (e) {
      // 404: the link or this control is gone; refetch so the page says so.
      if (e instanceof ApiError && e.status === 404) void qc.invalidateQueries({ queryKey: publicPanelKey(token) })
      setError(e instanceof ApiError ? e.message : 'Could not send')
      return false
    } finally {
      setBusy(false)
    }
  }
  const footer = (
    <>
      {error && <p role="alert" className="text-xs text-destructive">{error}</p>}
      {confirm.dialog}
    </>
  )
  return { act, footer, busy }
}

/** same is the one value every target reports, or undefined when they differ or none has reported. */
function same(widget: PublicWidget, values: LiveValues): number | undefined {
  const vs = widget.targets.map((t) => values[t.ref]?.v)
  return vs[0] != null && vs.every((v) => v === vs[0]) ? vs[0] : undefined
}

function SwitchView({ token, widget, values }: Props) {
  const a = useAct(token, widget)
  return (
    <WidgetFrame widget={widget}>
      <Toggle aria-label={widget.title || 'Switch'} checked={same(widget, values) === 1} disabled={a.busy} onCheckedChange={(next) => void a.act({ value: next ? 1 : 0 })} />
      {a.footer}
    </WidgetFrame>
  )
}

function ButtonView({ token, widget }: Props) {
  const a = useAct(token, widget)
  const held = useRef<Promise<boolean>>(undefined)
  const press = () => {
    if (!held.current) held.current = a.act({})
  }
  const release = () => {
    const p = held.current
    held.current = undefined
    if (p) void p.then((sent) => sent && a.act({ release: true }))
  }
  // As in widgets/Button: release however the press ends, also when the pointer leaves or the widget unmounts mid-hold.
  const latest = useRef(release)
  latest.current = release
  useEffect(() => () => latest.current(), [])
  const keyed = (e: KeyboardEvent) => e.key === ' ' || e.key === 'Enter'
  const hold = opt(widget, 'momentary', false)
    ? {
        onPointerDown: (e: PointerEvent<HTMLElement>) => { e.currentTarget.setPointerCapture?.(e.pointerId); press() },
        onPointerUp: release, onPointerCancel: release, onLostPointerCapture: release, onBlur: release,
        onKeyDown: (e: KeyboardEvent) => { if (keyed(e) && !e.repeat) press() },
        onKeyUp: (e: KeyboardEvent) => { if (keyed(e)) release() },
      }
    : { onClick: () => void a.act({}) }
  return (
    <WidgetFrame widget={widget}>
      <Button className="w-full" {...hold}>{opt(widget, 'label', widget.title || 'Press')}</Button>
      {a.footer}
    </WidgetFrame>
  )
}

function SliderView({ token, widget, values }: Props) {
  const a = useAct(token, widget)
  const min = widget.min ?? 0
  const max = widget.max ?? 1000
  const shown = same(widget, values)
  const [drag, setDrag] = useState<number>()
  return (
    <WidgetFrame widget={widget}>
      <Slider thumbLabel={widget.title || 'Slider'} min={min} max={max} step={opt(widget, 'step', 10)} value={drag ?? shown ?? min}
        onValueChange={(v) => setDrag(v as number)}
        onValueCommitted={(v) => { setDrag(undefined); void a.act({ value: v as number }) }} />
      <p className="text-xs text-muted-foreground">{drag ?? shown ?? 'mixed'}</p>
      {a.footer}
    </WidgetFrame>
  )
}

function NumberView({ token, widget, values }: Props) {
  const a = useAct(token, widget)
  const [text, setText] = useState('')
  const shown = same(widget, values)
  return (
    <WidgetFrame widget={widget}>
      <form className="flex gap-2" onSubmit={(e) => {
        e.preventDefault()
        const v = Number(text)
        if (text !== '' && Number.isInteger(v)) void a.act({ value: v }).then((ok) => ok && setText(''))
      }}>
        <Input type="number" aria-label={widget.title || 'Number'} min={widget.min} max={widget.max}
          placeholder={shown == null ? '' : String(shown)} value={text} onChange={(e) => setText(e.target.value)} />
        <Button type="submit" variant="outline">Set</Button>
      </form>
      {a.footer}
    </WidgetFrame>
  )
}

const views: Record<PublicWidget['type'], (p: Props) => React.ReactElement> = {
  value: Value, led: Lamp, status: Lamp, gauge: Gauge, chart: Chart, text: Text,
  switch: SwitchView, button: ButtonView, slider: SliderView, number: NumberView,
}

/** PublicWidgetView draws one widget from refs and live values; controls go through the act endpoint only. */
export function PublicWidgetView(p: Props) {
  const C = views[p.widget.type]
  return <C {...p} />
}
