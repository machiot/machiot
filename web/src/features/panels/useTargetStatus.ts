import { useQueries, useQuery } from '@tanstack/react-query'
import { capsOf, devicesQuery } from '@/api/devices'
import { loopQuery } from '@/api/loop'
import type { PanelTarget } from '@/api/panels'
import { pinsQuery } from '@/api/pins'
import { useOrgId } from '@/app/session'
import { sourceOf } from './doc'

export type TargetState = 'failed' | 'unusable' | 'offline' | 'pending' | 'live'
export type TargetStatus = { state: TargetState; reason?: string }

/** TargetFacts is what one target's queries say; useTargetStatus (Task 8) fills it in. */
export type TargetFacts = {
  online?: boolean
  gone?: boolean // the device was deleted
  unusable?: string // why the source can't be used (wrong pin mode, no gpio cap, param gone)
  pending?: boolean // sent, no ack or reported value yet
  failed?: string // the last command's rejection or error
}

const order: TargetState[] = ['failed', 'unusable', 'offline', 'pending', 'live']

export function statusOf(f: TargetFacts): TargetStatus {
  if (f.failed) return { state: 'failed', reason: f.failed }
  if (f.gone) return { state: 'unusable', reason: 'device removed' }
  if (f.unusable) return { state: 'unusable', reason: f.unusable }
  if (!f.online) return f.pending ? { state: 'offline', reason: 'queued' } : { state: 'offline' }
  if (f.pending) return { state: 'pending' }
  return { state: 'live' }
}

/** worst is the most severe state, for the widget's one dot. */
export const worst = (states: TargetState[]): TargetState =>
  order[Math.min(...states.map((s) => order.indexOf(s)), order.length - 1)]

/** summary is the partial-state line in the widget body, or '' when there is nothing to say. */
export function summary(list: TargetStatus[]): string {
  const offline = list.filter((s) => s.state === 'offline').length
  if (offline) return `${offline} device${offline > 1 ? 's' : ''} offline`
  const pending = list.filter((s) => s.state === 'pending').length
  if (pending) return `${list.length - pending} of ${list.length} confirmed`
  return ''
}

/** unusableReason is why a control can't drive this target, or undefined. Displays pass control=false. */
export function unusableReason(t: PanelTarget, caps: string[], pinMode: string | undefined, hasParam: boolean, control: boolean): string | undefined {
  const s = sourceOf(t)
  if (s === 'pin' && !caps.includes('gpio')) return 'this device runs a loop build without gpio; use a param'
  if (s === 'param' && !hasParam) return `param ${t.param} is not in the device's loop`
  if (control && s === 'pin' && pinMode !== undefined) {
    const want = t.pwm ? 'pwm' : undefined
    if (want && pinMode !== 'pwm') return `pin ${t.pin} is not PWM, set it on the Pins tab`
    if (!want && pinMode !== 'output' && pinMode !== 'pwm') return `pin ${t.pin} is an ${pinMode || 'unset'} pin, set it on the Pins tab`
  }
  return undefined
}

/** useTargetStatus is the widget's dot: every target's state from presence, pins, loop and caps, plus extra facts
 * (index-aligned with targets) a control adds for its own sends. */
export function useTargetStatus(targets: PanelTarget[], control: boolean, extra: TargetFacts[] = []) {
  const orgId = useOrgId()
  const devices = useQuery(devicesQuery(orgId)).data
  const pins = useQueries({ queries: targets.map((t) => ({ ...pinsQuery(orgId, t.device), enabled: sourceOf(t) === 'pin' })) })
  const loops = useQueries({ queries: targets.map((t) => ({ ...loopQuery(orgId, t.device), enabled: sourceOf(t) === 'param' })) })
  const list = targets.map((t, i): TargetStatus => {
    const d = devices?.find((x) => x.id === t.device)
    const pin = pins[i].data?.find((p) => p.pin === t.pin)
    const hasParam = !!loops[i].data?.params?.some((p) => p.name === t.param)
    return statusOf({
      online: d?.online,
      gone: !!devices && !d,
      unusable: d && unusableReason(t, capsOf(d), pin?.reported_mode, hasParam, control),
      pending: pin?.pending,
      ...extra[i],
    })
  })
  return { state: worst(list.map((s) => s.state)), list, text: summary(list) }
}
