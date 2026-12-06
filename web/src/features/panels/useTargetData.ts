import { useQueries, useQuery } from '@tanstack/react-query'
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
  const value = useReported([t])[0]
  return { device, gone, pin, param, loop: loop.data, latest, value, label: targetLabel(t, device?.name ?? t.device) }
}

/** useReported is each target's reported value (index-aligned, null when unknown): the one rule behind useTargetData and the controls. */
export function useReported(targets: PanelTarget[]): (number | null)[] {
  const orgId = useOrgId()
  const devices = useQuery(devicesQuery(orgId)).data
  const on = (t: PanelTarget, ...kinds: (string | undefined)[]) => kinds.includes(sourceOf(t)) && !!devices?.some((d) => d.id === t.device)
  const pins = useQueries({ queries: targets.map((t) => ({ ...pinsQuery(orgId, t.device), enabled: on(t, 'pin') })) })
  const loops = useQueries({ queries: targets.map((t) => ({ ...loopQuery(orgId, t.device), enabled: on(t, 'param', 'loop') })) })
  const series = useQueries({
    queries: targets.map((t) => ({ ...seriesQuery(orgId, t.device, t.telemetry ? [t.telemetry] : [], LATEST_RANGE), enabled: on(t, 'telemetry') })),
  })
  return targets.map((t, i) => {
    switch (sourceOf(t)) {
      case 'pin': return pins[i].data?.find((p) => p.pin === t.pin)?.reported_value ?? null
      case 'param': return loops[i].data?.params?.find((p) => p.name === t.param)?.value ?? null
      case 'telemetry': return series[i].data?.find((s) => s.key === t.telemetry)?.points.at(-1)?.v ?? null
      case 'presence': return devices?.find((d) => d.id === t.device)?.online ? 1 : 0
      case 'loop': return loops[i].data?.reported_state === 'run' ? 1 : 0
      default: return null
    }
  })
}

/** useBounds is the range every target accepts: a pin takes duty 0..1000, a param its own min..max; the overlap. */
export function useBounds(targets: PanelTarget[]): [number, number] {
  const orgId = useOrgId()
  const loops = useQueries({ queries: targets.map((t) => ({ ...loopQuery(orgId, t.device), enabled: sourceOf(t) === 'param' })) })
  let lo = 0
  let hi = 1000
  targets.forEach((t, i) => {
    const p = sourceOf(t) === 'param' ? loops[i].data?.params?.find((x) => x.name === t.param) : undefined
    if (p) { lo = Math.max(lo, p.min); hi = Math.min(hi, p.max) }
  })
  return [lo, hi]
}
