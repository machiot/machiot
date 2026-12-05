import { useState } from 'react'
import { Input } from '@/components/ui/input'
import { useControl } from '../useControl'
import { useBounds, useLabels, useReported } from '../useTargetData'
import { WidgetFrame } from '../WidgetFrame'
import type { WidgetProps } from './types'

/** NumberInput is the slider's twin: one typed value to all targets, sent on Enter or blur. */
export function NumberInput({ widget, editing }: WidgetProps) {
  const c = useControl(widget, editing)
  const [min, max] = useBounds(widget.targets)
  const levels = useReported(widget.targets)
  const labels = useLabels(widget.targets)
  const shown = levels.every((v) => v === levels[0]) ? levels[0] : undefined
  const [text, setText] = useState<string>()
  const commit = () => {
    if (text === undefined) return
    const v = Math.round(Number(text))
    setText(undefined)
    if (Number.isFinite(v) && v >= min && v <= max && v !== shown) void c.send(widget.targets.map(() => v))
  }
  return (
    <WidgetFrame widget={widget} status={{ ...c.status, labels }}>
      <Input type="number" aria-label={widget.title || 'Number'} min={min} max={max} disabled={!!c.blocked}
        placeholder={shown === undefined ? 'mixed' : undefined}
        value={text ?? (shown ?? '')} onChange={(e) => setText(e.target.value)}
        onBlur={commit} onKeyDown={(e) => e.key === 'Enter' && commit()} />
      {c.blocked && <p className="text-xs text-muted-foreground">{c.blocked}</p>}
      {c.dialog}
    </WidgetFrame>
  )
}
