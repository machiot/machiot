import { Switch as Toggle } from '@/components/ui/switch'
import { useControl } from '../useControl'
import { useLabels, useReported } from '../useTargetData'
import { WidgetFrame } from '../WidgetFrame'
import type { WidgetProps } from './types'

export function Switch({ widget, editing }: WidgetProps) {
  const c = useControl(widget, editing)
  const levels = useReported(widget.targets)
  const labels = useLabels(widget.targets)
  const on = levels.every((v) => v === 1)
  const mixed = !on && levels.some((v) => v === 1)
  return (
    <WidgetFrame widget={widget} status={{ ...c.status, labels }}>
      <div className="flex items-center gap-3">
        <Toggle aria-label={widget.title || 'Switch'} checked={on} disabled={!!c.blocked}
          onCheckedChange={(next) => void c.send(widget.targets.map(() => (next ? 1 : 0)))} />
        {mixed && <span className="text-xs text-muted-foreground">mixed</span>}
        {c.blocked && <span className="text-xs text-muted-foreground">{c.blocked}</span>}
      </div>
      {c.dialog}
    </WidgetFrame>
  )
}
