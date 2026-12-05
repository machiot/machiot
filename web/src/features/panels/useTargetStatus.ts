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
