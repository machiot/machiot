import { useState } from 'react'
import { Slider } from '@/components/ui/slider'
import { useControl } from '../useControl'
import { useBounds, useLabels, useReported } from '../useTargetData'
import { WidgetFrame } from '../WidgetFrame'
import { opt, type WidgetProps } from './types'

/** SliderWidget sends one value to all targets, over the overlap of their ranges, on release. */
export function SliderWidget({ widget, editing }: WidgetProps) {
  const c = useControl(widget, editing)
  const [min, max] = useBounds(widget.targets)
  const levels = useReported(widget.targets)
  const labels = useLabels(widget.targets)
  const shown = levels.every((v) => v === levels[0]) ? (levels[0] ?? min) : undefined
  const [drag, setDrag] = useState<number>()
  // After release the thumb stays where it was sent until the device's reported value moves, so it doesn't snap back.
  const [held, setHeld] = useState<{ v: number; from?: number }>()
  // The reported value moving away from where the send began, or a failed target, ends the hold.
  if (held && held.from !== shown) setHeld(undefined)
  const failed = c.status.list.some((x) => x.state === 'failed')
  const settled = held && !failed ? held.v : shown
  return (
    <WidgetFrame widget={widget} status={{ ...c.status, labels }}>
      <div className="flex h-full flex-col justify-center gap-2">
        <Slider thumbLabel={widget.title || 'Slider'} min={min} max={max} step={opt(widget, 'step', 10)}
          value={drag ?? settled ?? min} disabled={!!c.blocked}
          onValueChange={(v) => setDrag(v as number)}
          onValueCommitted={(v) => { setDrag(undefined); setHeld({ v: v as number, from: shown }); void c.send(widget.targets.map(() => v as number)) }} />
        <p className="text-center">
          {(drag ?? settled) === undefined
            ? <span className="text-sm text-muted-foreground">mixed</span>
            : <span className="text-xl font-medium tabular-nums">{drag ?? settled}</span>}
          {c.blocked && <span className="block text-sm text-muted-foreground">{c.blocked}</span>}
        </p>
      </div>
      {c.dialog}
    </WidgetFrame>
  )
}
