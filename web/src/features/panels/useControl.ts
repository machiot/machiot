import { useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { sendPinCommand } from '@/api/commands'
import { putLoopParam } from '@/api/loop'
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
  const [facts, setFacts] = useState<TargetFacts[]>([])
  const status = useTargetStatus(widget.targets, true, facts)
  const canOperate = hasRole(session, 'operator')
  const blocked = !canOperate ? 'operator role needed' : editing ? 'not in edit mode' : undefined

  async function send(values: (number | undefined)[]) {
    if (blocked) return
    if (opt(widget, 'confirm', false) && !(await confirm.ask({ title: `Send to ${widget.title || widget.type}?`, action: 'Send' }))) return
    const out = await Promise.all(
      widget.targets.map(async (t, i): Promise<TargetFacts> => {
        const v = values[i]
        if (v === undefined) return {}
        try {
          if (sourceOf(t) === 'param') {
            // ponytail: a param put has no command id; pending lasts while the request is in flight only.
            await putLoopParam(t.device, t.param!, v)
            return {}
          }
          const mode = qc.getQueryData<Pin[]>(pinsKey(orgId, t.device))?.find((p) => p.pin === t.pin)?.reported_mode
          const pwm = t.pwm || (widget.type !== 'switch' && widget.type !== 'button' && mode === 'pwm')
          await sendPinCommand(qc, orgId, t.device, pwm ? { name: 'pwm.set', args: { p: t.pin!, duty: v } } : { name: 'pin.write', args: { p: t.pin!, v } })
          return {}
        } catch (e) {
          // ponytail: only send errors mark a target failed; a later async `rejected` shows as the value rolling back.
          // Upgrade: keep each send's command id and read commandQuery(...).status into `failed`.
          return { failed: e instanceof Error ? e.message : 'failed' }
        }
      }),
    )
    setFacts(out)
  }
  return { send, status, canOperate, blocked, dialog: confirm.dialog }
}
