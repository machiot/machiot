import type { PanelTarget } from '@/api/panels'
import { useLabels, useTargetData } from '../useTargetData'
import { useTargetStatus } from '../useTargetStatus'
import { WidgetFrame } from '../WidgetFrame'
import { opt, type WidgetProps } from './types'

const len = Math.PI * 40 // semicircle of r=40

function Arc({ t, label, min, max, unit, decimals }: { t: PanelTarget; label: string; min: number; max: number; unit: string; decimals: number }) {
  const { value } = useTargetData(t)
  const f = value == null ? 0 : Math.min(1, Math.max(0, (value - min) / (max - min || 1)))
  const shown = value == null ? undefined : value.toFixed(decimals)
  return (
    <figure className="flex flex-col items-center">
      <svg viewBox="0 0 100 56" className="w-24" role="img" aria-label={`${label}: ${shown ?? 'no value'} ${unit}`}>
        <path d="M10 50 A40 40 0 0 1 90 50" fill="none" stroke="currentColor" className="text-muted" strokeWidth="8" />
        <path d="M10 50 A40 40 0 0 1 90 50" fill="none" stroke="currentColor" className="text-primary" strokeWidth="8"
          strokeDasharray={`${f * len} ${len}`} />
      </svg>
      <figcaption className="text-sm tabular-nums">{shown ?? '—'} {unit}</figcaption>
    </figure>
  )
}

/** Gauge draws one arc per target, sharing min and max. */
export function Gauge({ widget }: WidgetProps) {
  const s = useTargetStatus(widget.targets)
  const labels = useLabels(widget.targets)
  const min = opt(widget, 'min', 0), max = opt(widget, 'max', 100)
  return (
    <WidgetFrame widget={widget} status={{ ...s, labels }}>
      <div className="flex h-full items-center justify-around">
        {widget.targets.map((t, i) => <Arc key={i} t={t} label={labels[i]} min={min} max={max} unit={opt(widget, 'unit', '')} decimals={opt(widget, 'decimals', 1)} />)}
      </div>
    </WidgetFrame>
  )
}
