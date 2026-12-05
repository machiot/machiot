import { Tooltip, TooltipPopup, TooltipTrigger } from '@/components/ui/tooltip'
import { cn } from '@/lib/utils'
import type { TargetState, TargetStatus } from './useTargetStatus'

const look: Record<TargetState, { cls: string; label: string }> = {
  live: { cls: 'bg-emerald-500', label: 'Live' },
  pending: { cls: 'bg-amber-500', label: 'Pending' },
  offline: { cls: 'border-2 border-muted-foreground bg-transparent', label: 'Offline' },
  unusable: { cls: 'bg-muted-foreground/50 line-through', label: 'Unusable' },
  failed: { cls: 'bg-destructive', label: 'Failed' },
}

// The kit has no popover, so the per-target detail is a tooltip (hover and keyboard focus).
export function StatusDot({ state, list, labels }: { state: TargetState; list: TargetStatus[]; labels: string[] }) {
  return (
    <Tooltip>
      <TooltipTrigger aria-label={`Status: ${look[state].label}`} className="p-1">
        <span className={cn('block size-2.5 rounded-full', look[state].cls)} />
      </TooltipTrigger>
      <TooltipPopup>
        <ul className="px-1 py-0.5 text-sm">
          {list.map((s, i) => (
            <li key={i}>
              {labels[i]}: {look[s.state].label.toLowerCase()}
              {s.reason ? `, ${s.reason}` : ''}
            </li>
          ))}
        </ul>
      </TooltipPopup>
    </Tooltip>
  )
}
