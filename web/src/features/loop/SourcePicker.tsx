import { useQuery } from '@tanstack/react-query'
import { boardOf } from '@/api/boards'
import { devicesQuery } from '@/api/devices'
import { graphOf, loopQuery } from '@/api/loop'
import { useOrgId } from '@/app/session'
import { NativeSelect } from '@/components/ui/native-select'

/** Source is a REMOTE's source (docs/loop.md §Graph): {device, pin} or {device, emit: <graph id>}. */
export type Source = { device?: string; pin?: number; emit?: string }

/**
 * SourcePicker picks another device of the organisation, then one of its unreserved profile pins or
 * a labelled EMIT_EVT node of its stored loop. Choosing a device clears the signal; the compiler
 * reports a source left without one.
 */
export function SourcePicker({ id, self, value, disabled, onSet }: {
  id: string; self: string; value: Source | undefined; disabled: boolean; onSet: (s: Source) => void
}) {
  const orgId = useOrgId()
  const { data: devices = [] } = useQuery(devicesQuery(orgId))
  const dev = value?.device
  const { data: peerLoop } = useQuery({ ...loopQuery(orgId, dev ?? ''), enabled: !!dev })
  const pins = (boardOf(devices.find((d) => d.id === dev)?.board ?? '')?.pins ?? []).filter((p) => !p.reserved)
  const events = graphOf(peerLoop ?? null).nodes.filter((n) => n.type === 'EMIT_EVT' && n.label)
  const signal = value?.emit ? `emit:${value.emit}` : value?.pin !== undefined ? `pin:${value.pin}` : ''
  const pick = (s: string) => onSet(s.startsWith('pin:') ? { device: dev, pin: Number(s.slice(4)) } : { device: dev, emit: s.slice(5) })
  return (
    <div className="space-y-2">
      <NativeSelect id={id} value={dev ?? ''} disabled={disabled} onChange={(e) => onSet({ device: e.target.value })}>
        <option value="" disabled>
          Choose a device
        </option>
        {devices
          .filter((d) => d.id !== self && d.status !== 'revoked')
          .map((d) => <option key={d.id} value={d.id}>{d.name}</option>)}
      </NativeSelect>
      {dev && (
        <NativeSelect aria-label="Signal" value={signal} disabled={disabled} onChange={(e) => pick(e.target.value)}>
          <option value="" disabled>
            Choose a pin or event
          </option>
          <optgroup label="Pins">
            {pins.map((p) => <option key={p.p} value={`pin:${p.p}`}>{p.label}</option>)}
          </optgroup>
          {events.length > 0 && (
            <optgroup label="Loop events">
              {events.map((n) => <option key={n.id} value={`emit:${n.id}`}>{n.label}</option>)}
            </optgroup>
          )}
        </NativeSelect>
      )}
    </div>
  )
}
