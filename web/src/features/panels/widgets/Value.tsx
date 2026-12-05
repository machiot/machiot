import type { PanelTarget, PanelWidget } from '@/api/panels'
import { useLabels, useTargetData } from '../useTargetData'
import { useTargetStatus } from '../useTargetStatus'
import { WidgetFrame } from '../WidgetFrame'
import { opt, type WidgetProps } from './types'

function Row({ t, w, label }: { t: PanelTarget; w: PanelWidget; label: string }) {
  const d = useTargetData(t)
  const v = d.value == null ? '—' : d.value.toFixed(opt(w, 'decimals', 1))
  return (
    <li className="flex justify-between gap-2">
      <span className="truncate text-muted-foreground">{label}</span>
      <span className="tabular-nums">{v} {opt(w, 'unit', '')}</span>
    </li>
  )
}

export function Value({ widget }: WidgetProps) {
  const s = useTargetStatus(widget.targets, false)
  const labels = useLabels(widget.targets)
  return (
    <WidgetFrame widget={widget} status={{ ...s, labels }}>
      <ul className="space-y-1 text-sm">{widget.targets.map((t, i) => <Row key={i} t={t} w={widget} label={labels[i]} />)}</ul>
    </WidgetFrame>
  )
}
