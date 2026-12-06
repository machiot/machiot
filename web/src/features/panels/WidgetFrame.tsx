import type { ReactNode } from 'react'
import type { PanelWidget } from '@/api/panels'
import { StatusDot } from './StatusDot'
import type { TargetState, TargetStatus } from './useTargetStatus'

export type FrameStatus = { state: TargetState; list: TargetStatus[]; text: string; labels: string[] }

/** WidgetFrame is a widget's labelled region: title, status dot, body and the partial-state line. */
export function WidgetFrame({ widget, status, children }: { widget: Pick<PanelWidget, 'title' | 'type'> & { targets: unknown[] }; status?: FrameStatus; children: ReactNode }) {
  const dim = status?.state === 'offline' || status?.state === 'unusable'
  return (
    <section aria-label={widget.title || widget.type} className="flex h-full flex-col rounded-lg border bg-card p-3">
      <header className="flex items-center justify-between gap-2">
        <h3 className="truncate text-base font-medium">{widget.title}</h3>
        {status && widget.targets.length > 0 && <StatusDot state={status.state} list={status.list} labels={status.labels} />}
      </header>
      <div className={dim ? 'min-h-0 flex-1 opacity-60' : 'min-h-0 flex-1'}>{children}</div>
      {status?.text && <p className="text-sm text-muted-foreground">{status.text}</p>}
    </section>
  )
}
