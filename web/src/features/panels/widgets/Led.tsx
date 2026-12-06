import type { PanelTarget } from '@/api/panels'
import { cn } from '@/lib/utils'
import { useLabels, useTargetData } from '../useTargetData'
import { useTargetStatus } from '../useTargetStatus'
import { WidgetFrame } from '../WidgetFrame'
import type { WidgetProps } from './types'

const lit = (on: boolean) => (on ? 'bg-emerald-500' : 'bg-muted ring-1 ring-border ring-inset')

function Dot({ t, label }: { t: PanelTarget; label: string }) {
  const on = (useTargetData(t).value ?? 0) > 0
  return (
    <li className="flex items-center gap-1.5 text-base">
      <span aria-hidden className={cn('size-3 rounded-full', lit(on))} />
      <span>{label}</span>
      <span className="sr-only">{on ? 'on' : 'off'}</span>
    </li>
  )
}

/** Single is the one-source layout: a large LED centred, its source under it. */
function Single({ t, label }: { t: PanelTarget; label: string }) {
  const on = (useTargetData(t).value ?? 0) > 0
  return (
    <div className="flex h-full flex-col items-center justify-center gap-2 text-center">
      <span aria-hidden className={cn('size-10 rounded-full transition-colors', lit(on), on && 'shadow-[0_0_16px_rgb(16_185_129/0.6)]')} />
      <p className="max-w-full truncate text-sm text-muted-foreground">{label}</p>
      <span className="sr-only">{on ? 'on' : 'off'}</span>
    </div>
  )
}

export function Led({ widget }: WidgetProps) {
  const s = useTargetStatus(widget.targets)
  const labels = useLabels(widget.targets)
  return (
    <WidgetFrame widget={widget} status={{ ...s, labels }}>
      {widget.targets.length === 1
        ? <Single t={widget.targets[0]} label={labels[0]} />
        : <ul className="flex flex-wrap gap-3">{widget.targets.map((t, i) => <Dot key={i} t={t} label={labels[i]} />)}</ul>}
    </WidgetFrame>
  )
}
