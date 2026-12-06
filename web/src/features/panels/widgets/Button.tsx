import { useEffect, useRef, type KeyboardEvent, type PointerEvent } from 'react'
import { Button as UiButton } from '@/components/ui/button'
import { useControl } from '../useControl'
import { useLabels } from '../useTargetData'
import { WidgetFrame } from '../WidgetFrame'
import { opt, type WidgetProps } from './types'

/** Button is a scene: each target gets its value. Momentary sends the opposite on release, however the press ends. */
export function Button({ widget, editing }: WidgetProps) {
  const c = useControl(widget, editing)
  const labels = useLabels(widget.targets)
  const values = widget.targets.map((t) => t.value ?? 0)
  const momentary = opt(widget, 'momentary', false)
  // The press in flight (resolves true once it went out). Set while held, cleared by the first release.
  const held = useRef<Promise<boolean>>(undefined)
  const press = () => {
    if (!held.current) held.current = c.send(values)
  }
  // release runs once per press and only if the press was sent; it skips the lock and the confirm so an output never stays on.
  const release = () => {
    const p = held.current
    held.current = undefined
    if (p) void p.then((sent) => sent && c.send(values.map((v, i) => (widget.targets[i].pwm ? 0 : v ? 0 : 1)), true))
  }
  // The browser may drop pointer and blur events when the button is disabled or removed mid-hold; release then too.
  const latest = useRef(release)
  latest.current = release
  useEffect(() => { if (c.blocked) latest.current() }, [c.blocked])
  useEffect(() => () => latest.current(), [])
  const keyed = (e: KeyboardEvent) => e.key === ' ' || e.key === 'Enter'
  const hold = momentary
    ? {
        onPointerDown: (e: PointerEvent<HTMLElement>) => { e.currentTarget.setPointerCapture?.(e.pointerId); press() },
        onPointerUp: release,
        onPointerCancel: release,
        onLostPointerCapture: release,
        onBlur: release,
        onKeyDown: (e: KeyboardEvent) => { if (keyed(e) && !e.repeat) press() },
        onKeyUp: (e: KeyboardEvent) => { if (keyed(e)) release() },
      }
    : { onClick: () => void c.send(values) }
  return (
    <WidgetFrame widget={widget} status={{ ...c.status, labels }}>
      <div className="flex h-full flex-col items-center justify-center gap-2">
        <UiButton className="w-full" disabled={!!c.blocked} {...hold}>
          {opt(widget, 'label', widget.title || 'Press')}
        </UiButton>
        {c.blocked && <p className="text-sm text-muted-foreground">{c.blocked}</p>}
      </div>
      {c.dialog}
    </WidgetFrame>
  )
}
