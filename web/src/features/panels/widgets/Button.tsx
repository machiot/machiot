import { Button as UiButton } from '@/components/ui/button'
import { useControl } from '../useControl'
import { useLabels } from '../useTargetData'
import { WidgetFrame } from '../WidgetFrame'
import { opt, type WidgetProps } from './types'

/** Button is a scene: each target gets its value. Momentary sends the opposite on release. */
export function Button({ widget, editing }: WidgetProps) {
  const c = useControl(widget, editing)
  const labels = useLabels(widget.targets)
  const values = widget.targets.map((t) => t.value ?? 0)
  const momentary = opt(widget, 'momentary', false)
  return (
    <WidgetFrame widget={widget} status={{ ...c.status, labels }}>
      <UiButton className="w-full" disabled={!!c.blocked}
        onPointerDown={momentary ? () => void c.send(values) : undefined}
        onPointerUp={momentary ? () => void c.send(values.map((v, i) => (widget.targets[i].pwm ? 0 : v ? 0 : 1))) : undefined}
        onClick={momentary ? undefined : () => void c.send(values)}>
        {opt(widget, 'label', widget.title || 'Press')}
      </UiButton>
      {c.blocked && <p className="text-xs text-muted-foreground">{c.blocked}</p>}
      {c.dialog}
    </WidgetFrame>
  )
}
