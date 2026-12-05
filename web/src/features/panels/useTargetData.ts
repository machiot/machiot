import { useQuery } from '@tanstack/react-query'
import { devicesQuery } from '@/api/devices'
import { loopQuery } from '@/api/loop'
import type { PanelTarget } from '@/api/panels'
import { pinsQuery } from '@/api/pins'
import { seriesQuery } from '@/api/telemetry'
import { useOrgId } from '@/app/session'
import { sourceOf, targetLabel } from './doc'

const LATEST_RANGE = 15 * 60 // seconds of history to find a telemetry key's latest value

/** useLabels names each target with its device's name, for headers and the status popover. */
export function useLabels(targets: PanelTarget[]): string[] {
  const devices = useQuery(devicesQuery(useOrgId())).data
  return targets.map((t) => targetLabel(t, devices?.find((d) => d.id === t.device)?.name ?? t.device))
}

/** useTargetData reads one target from the queries the live socket keeps fresh. */
export function useTargetData(t: PanelTarget) {
  const orgId = useOrgId()
  const kind = sourceOf(t)
  const devices = useQuery(devicesQuery(orgId))
  const device = devices.data?.find((d) => d.id === t.device)
  const gone = devices.isSuccess && !device
  const pins = useQuery({ ...pinsQuery(orgId, t.device), enabled: kind === 'pin' && !!device })
  const loop = useQuery({ ...loopQuery(orgId, t.device), enabled: (kind === 'param' || kind === 'loop') && !!device })
  const series = useQuery({
    ...seriesQuery(orgId, t.device, t.telemetry ? [t.telemetry] : [], LATEST_RANGE),
    enabled: kind === 'telemetry' && !!device,
  })
  const pin = pins.data?.find((p) => p.pin === t.pin)
  const param = loop.data?.params?.find((p) => p.name === t.param)
  const points = series.data?.find((s) => s.key === t.telemetry)?.points
  const latest = points?.length ? points[points.length - 1].v : undefined
  const value =
    kind === 'pin' ? (pin?.reported_value ?? null)
    : kind === 'param' ? (param?.value ?? null)
    : kind === 'telemetry' ? (latest ?? null)
    : kind === 'presence' ? (device?.online ? 1 : 0)
    : kind === 'loop' ? (loop.data?.reported_state === 'run' ? 1 : 0)
    : null
  return { device, gone, pin, param, loop: loop.data, latest, value, label: targetLabel(t, device?.name ?? t.device) }
}
