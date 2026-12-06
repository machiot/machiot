import { useQuery } from '@tanstack/react-query'
import { useMemo } from 'react'
import type { Board } from '@/api/boards'
import { graphOf, type Loop } from '@/api/loop'
import { pinsQuery } from '@/api/pins'
import { seriesQuery } from '@/api/telemetry'
import { useOrgId } from '@/app/session'
import { show } from '@/features/pins/PinsPage'

const io = new Set(['DIN', 'AIN', 'DOUT', 'PWM'])
const emits = new Set(['EMIT_EVT', 'EMIT_TELEM'])

/** keyOf is the telemetry key an emit node is sent under: its name, or loop.<slot> from a build before names. */
const keyOf = (loop: Loop, n: { id: string; params?: Record<string, unknown> }) =>
  typeof n.params?.name === 'string' && n.params.name !== '' ? n.params.name : `loop.${loop.slots[n.id]}`

/**
 * useLiveValues is the text under each node of the deployed graph, while the device reports the loop running:
 * - an I/O node shows its pin's reported value (pinsQuery, refreshed by the live pins event);
 * - an emit node shows its last point of 15 minutes under its name (appended by live telemetry);
 * - a PARAM shows its current value.
 */
export function useLiveValues(deviceId: string, loop: Loop | null, board: Board | undefined): Record<string, string> | undefined {
  const orgId = useOrgId()
  const on = loop?.reported_state === 'run'
  const keys = on ? graphOf(loop).nodes.filter((n) => emits.has(n.type) && n.id in loop.slots).map((n) => keyOf(loop, n)) : []
  const { data: pins } = useQuery({ ...pinsQuery(orgId, deviceId), enabled: on })
  const { data: series } = useQuery(seriesQuery(orgId, deviceId, keys, 900)) // disabled with no keys
  return useMemo(() => {
    if (!on || !loop) return undefined
    const byPin = new Map(pins?.map((p) => [p.pin, p] as const))
    const out: Record<string, string> = {}
    for (const n of graphOf(loop).nodes) {
      const p = n.params?.pin
      const s = typeof p === 'number' ? byPin.get(p) : undefined
      if (io.has(n.type) && s) out[n.id] = show(s.reported_mode, s.reported_value, board)
      if (n.type === 'PARAM') {
        const v = loop.params.find((x) => x.name === n.params?.name)?.value
        if (v !== undefined) out[n.id] = String(v)
      }
      if (emits.has(n.type)) {
        const v = series?.find((x) => x.key === keyOf(loop, n))?.points.at(-1)?.v
        if (v !== undefined) out[n.id] = String(v)
      }
    }
    return out
  }, [loop, pins, series, board])
}
