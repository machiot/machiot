import type { PanelTarget } from '@/api/panels'
import { ago } from '@/lib/format'
import { cn } from '@/lib/utils'
import { useNow } from '../useNow'
import { useLabels, useTargetData } from '../useTargetData'
import { useTargetStatus } from '../useTargetStatus'
import { WidgetFrame } from '../WidgetFrame'
import type { WidgetProps } from './types'

function DeviceRow({ t }: { t: PanelTarget }) {
  const { device } = useTargetData(t)
  useNow(30_000) // keeps "last seen … ago" current
  if (!device) return <li className="text-muted-foreground">{t.device}: removed</li>
  return (
    <li className="flex items-center justify-between gap-2">
      <span className="flex items-center gap-1.5">
        <span aria-hidden className={cn('size-2 rounded-full', device.online ? 'bg-emerald-500' : 'bg-muted-foreground')} />
        {device.name}<span className="sr-only">{device.online ? 'online' : 'offline'}</span>
      </span>
      <span className="text-muted-foreground">
        {device.online ? device.fw_version : device.last_seen ? `last seen ${ago(device.last_seen)}` : 'never seen'}
      </span>
    </li>
  )
}

export function Status({ widget }: WidgetProps) {
  const s = useTargetStatus(widget.targets)
  const labels = useLabels(widget.targets)
  return (
    <WidgetFrame widget={widget} status={{ ...s, labels }}>
      <ul className="space-y-1 text-base">{widget.targets.map((t, i) => <DeviceRow key={i} t={t} />)}</ul>
    </WidgetFrame>
  )
}
