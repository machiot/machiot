import type { PanelTarget } from '@/api/panels'
import { cn } from '@/lib/utils'
import { useLabels, useTargetData } from '../useTargetData'
import { useTargetStatus } from '../useTargetStatus'
import { WidgetFrame } from '../WidgetFrame'
import type { WidgetProps } from './types'

function Dot({ t, label }: { t: PanelTarget; label: string }) {
  const on = (useTargetData(t).value ?? 0) > 0
  return (
    <li className="flex items-center gap-1.5 text-sm">
      <span aria-hidden className={cn('size-3 rounded-full', on ? 'bg-emerald-500' : 'bg-muted')} />
      <span>{label}</span>
      <span className="sr-only">{on ? 'on' : 'off'}</span>
    </li>
  )
}

export function Led({ widget }: WidgetProps) {
  const s = useTargetStatus(widget.targets, false)
  const labels = useLabels(widget.targets)
  return (
    <WidgetFrame widget={widget} status={{ ...s, labels }}>
      <ul className="flex flex-wrap gap-3">{widget.targets.map((t, i) => <Dot key={i} t={t} label={labels[i]} />)}</ul>
    </WidgetFrame>
  )
}
