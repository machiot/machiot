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

/** Single is the one-source layout: the value large and centred, its source under it. */
function Single({ t, w, label }: { t: PanelTarget; w: PanelWidget; label: string }) {
  const d = useTargetData(t)
  const unit = opt(w, 'unit', '')
  return (
    <div className="flex h-full flex-col items-center justify-center text-center">
      <p className="tabular-nums">
        <span className="text-3xl font-medium">{d.value == null ? '—' : d.value.toFixed(opt(w, 'decimals', 1))}</span>
        {unit && <> <span className="text-sm text-muted-foreground">{unit}</span></>}
      </p>
      <p className="max-w-full truncate text-sm text-muted-foreground">{label}</p>
    </div>
  )
}

export function Value({ widget }: WidgetProps) {
  const s = useTargetStatus(widget.targets)
  const labels = useLabels(widget.targets)
  return (
    <WidgetFrame widget={widget} status={{ ...s, labels }}>
      {widget.targets.length === 1
        ? <Single t={widget.targets[0]} w={widget} label={labels[0]} />
        : <ul className="space-y-1 text-base">{widget.targets.map((t, i) => <Row key={i} t={t} w={widget} label={labels[i]} />)}</ul>}
    </WidgetFrame>
  )
}
