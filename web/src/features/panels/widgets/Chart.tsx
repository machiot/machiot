import { useQueries } from '@tanstack/react-query'
import { seriesQuery } from '@/api/telemetry'
import { useOrgId } from '@/app/session'
import { LineChart } from '@/components/LineChart'
import { useNow } from '../useNow'
import { useLabels } from '../useTargetData'
import { useTargetStatus } from '../useTargetStatus'
import { WidgetFrame } from '../WidgetFrame'
import { opt, type WidgetProps } from './types'

export const ranges: Record<string, number> = { '15m': 900, '1h': 3600, '6h': 21600, '24h': 86400, '7d': 604800 }

/** Chart reuses LineChart and seriesQuery, one query per target. */
export function Chart({ widget }: WidgetProps) {
  const orgId = useOrgId()
  const range = ranges[opt(widget, 'range', '1h')] ?? 3600
  const s = useTargetStatus(widget.targets)
  const labels = useLabels(widget.targets)
  const res = useQueries({
    queries: widget.targets.map((t) => ({ ...seriesQuery(orgId, t.device, t.telemetry ? [t.telemetry] : [], range), enabled: !!t.telemetry })),
  })
  // One series per target, named by its label so two devices' "temp" stay apart; key stays for unit and format.
  const series = res.flatMap((r, i) => (r.data ?? []).map((x) => ({ ...x, name: labels[i] })))
  // The window slides on its own, also while a device sends nothing.
  const now = useNow(15_000)
  return (
    <WidgetFrame widget={widget} status={{ ...s, labels }}>
      <LineChart label={widget.title || 'Chart'} series={series} from={now - range * 1000} to={now} />
    </WidgetFrame>
  )
}
