import { useQueries, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { commandQuery, sendPinCommand } from '@/api/commands'
import { putLoopInput, putLoopParam } from '@/api/loop'
import type { PanelWidget } from '@/api/panels'
import { pinsKey, type Pin } from '@/api/pins'
import { hasRole, useOrgId, useSession } from '@/app/session'
import { useConfirm } from '@/hooks/use-confirm'
import { sourceOf } from './doc'
import { useTargetStatus, type TargetFacts } from './useTargetStatus'
import { opt } from './widgets/types'

/** useControl sends a control widget's values, one request per target, and tracks each target's outcome. */
export function useControl(widget: PanelWidget, editing: boolean) {
  const qc = useQueryClient()
  const orgId = useOrgId()
  const session = useSession()
  const confirm = useConfirm()
  // Per target: the last send's error or command id. A target stays failed until its next send succeeds.
  const [sent, setSent] = useState<{ id?: string; error?: string }[]>([])
  const cmds = useQueries({ queries: widget.targets.map((t, i) => ({ ...commandQuery(orgId, t.device, sent[i]?.id ?? ''), enabled: !!sent[i]?.id })) })
  const facts = widget.targets.map((_, i): TargetFacts => {
    const c = cmds[i].data
    const bad = c && c.status !== 'pending' && c.status !== 'ok'
    return { failed: sent[i]?.error ?? (bad ? c.reason || c.status : undefined) }
  })
  const status = useTargetStatus(widget.targets, widget.type, facts)
  const canOperate = hasRole(session, 'operator')
  const blocked = !canOperate ? 'operator role needed' : editing ? 'not in edit mode' : undefined

  /** send sends one value per target (undefined skips). A release must reach the device, so it skips the lock and the confirm. */
  async function send(values: (number | undefined)[], release = false): Promise<boolean> {
    if (!release) {
      if (blocked) return false
      if (opt(widget, 'confirm', false) && !(await confirm.ask({ title: `Send to ${widget.title || widget.type}?`, action: 'Send' }))) return false
    }
    const mark = (i: number, v: { id?: string; error?: string }) => setSent((p) => { const n = [...p]; n[i] = v; return n })
    await Promise.all(
      widget.targets.map(async (t, i) => {
        const v = values[i]
        if (v === undefined || status.unusable[i]) return
        try {
          if (sourceOf(t) === 'param') {
            // ponytail: a param put has no command id; pending lasts while the request is in flight only.
            await putLoopParam(t.device, t.param!, v)
            mark(i, {})
            return
          }
          if (status.loopInput[i]) {
            // A press of the loop's input (loop.force); a momentary release hands the pin back to the hardware.
            await putLoopInput(t.device, t.pin!, release ? null : v)
            mark(i, {})
            return
          }
          const mode = qc.getQueryData<Pin[]>(pinsKey(orgId, t.device))?.find((p) => p.pin === t.pin)?.reported_mode
          const pwm = t.pwm || (widget.type !== 'switch' && widget.type !== 'button' && mode === 'pwm')
          const cmd = await sendPinCommand(qc, orgId, t.device, pwm ? { name: 'pwm.set', args: { p: t.pin!, duty: v } } : { name: 'pin.write', args: { p: t.pin!, v } })
          mark(i, { id: cmd.id })
        } catch (e) {
          mark(i, { error: e instanceof Error ? e.message : 'failed' })
        }
      }),
    )
    return true
  }
  return { send, status, canOperate, blocked, dialog: confirm.dialog }
}
