import { useQueries, useQuery } from '@tanstack/react-query'
import { capsOf, devicesQuery } from '@/api/devices'
import { loopQuery, type Loop } from '@/api/loop'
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

/** pinProblem is why a control of this widget type can't drive a pin in this mode, or undefined. The firmware refuses
 * pin.write on a PWM pin and the server takes pin.write only as 0 or 1, so on/off controls need output and duty controls need pwm. */
export function pinProblem(type: string, t: PanelTarget, mode: string | undefined): string | undefined {
  const want = type === 'slider' || type === 'number' || t.pwm ? 'pwm' : 'output'
  if (mode === want) return undefined
  return want === 'pwm' ? `pin ${t.pin} is not PWM, set it on the Pins tab` : `pin ${t.pin} is an ${mode || 'unset'} pin, set it on the Pins tab`
}

/** isLoopInput: on a loop build (no gpio) pin is one its loop reads, so a control presses it over loop.force. */
export const isLoopInput = (caps: string[], loop: Loop | null | undefined, pin: number | undefined): boolean =>
  !caps.includes('gpio') && !!loop?.inputs?.some((i) => i.pin === pin)

/** unusableReason is why a widget can't drive this target, or undefined. type is the control's widget type; displays omit it.
 * loopInput: the pin is one the device's loop reads (isLoopInput), which a control presses instead of writing. */
export function unusableReason(t: PanelTarget, caps: string[], pinMode: string | undefined, hasParam: boolean, type?: string, loopInput = false): string | undefined {
  const s = sourceOf(t)
  if (s === 'pin' && loopInput) return undefined
  if (s === 'pin' && !caps.includes('gpio')) return 'this device runs a loop build; pick a pin its loop reads, or a param'
  if (s === 'param' && !hasParam) return `param ${t.param} is not in the device's loop`
  if (type && s === 'pin' && pinMode !== undefined) return pinProblem(type, t, pinMode)
  return undefined
}

/** useTargetStatus is the widget's dot: every target's state from presence, pins, loop and caps, plus extra facts
 * (index-aligned with targets) a control adds for its own sends. type is the control's widget type; displays omit it. */
export function useTargetStatus(targets: PanelTarget[], type?: string, extra: TargetFacts[] = []) {
  const orgId = useOrgId()
  const devices = useQuery(devicesQuery(orgId)).data
  const pins = useQueries({ queries: targets.map((t) => ({ ...pinsQuery(orgId, t.device), enabled: sourceOf(t) === 'pin' })) })
  const loops = useQueries({ queries: targets.map((t) => ({ ...loopQuery(orgId, t.device), enabled: sourceOf(t) === 'param' || sourceOf(t) === 'pin' })) })
  const loopInput = targets.map((t, i) => {
    const d = devices?.find((x) => x.id === t.device)
    return !!d && sourceOf(t) === 'pin' && isLoopInput(capsOf(d), loops[i].data, t.pin)
  })
  // unusable is kept apart from list: a failed send outranks it there, yet send must still skip the target.
  const unusable = targets.map((t, i) => {
    const d = devices?.find((x) => x.id === t.device)
    const pin = pins[i].data?.find((p) => p.pin === t.pin)
    const hasParam = !!loops[i].data?.params?.some((p) => p.name === t.param)
    return d && unusableReason(t, capsOf(d), pin?.reported_mode, hasParam, type, loopInput[i])
  })
  const list = targets.map((t, i): TargetStatus => {
    const d = devices?.find((x) => x.id === t.device)
    return statusOf({
      online: d?.online,
      gone: !!devices && !d,
      unusable: unusable[i] || undefined,
      pending: pins[i].data?.find((p) => p.pin === t.pin)?.pending,
      ...extra[i],
    })
  })
  return { state: worst(list.map((s) => s.state)), list, text: summary(list), unusable: unusable.map((u) => !!u), loopInput }
}
