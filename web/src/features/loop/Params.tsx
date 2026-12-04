import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { loopKey, putLoopParam, type Loop } from '@/api/loop'
import { useOrgId } from '@/app/session'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'

/** ParamsPanel sets the stored loop's PARAM values, live on the device in either mode; a viewer sees them read-only. */
export function ParamsPanel({ deviceId, loop, canEdit }: { deviceId: string; loop: Loop; canEdit: boolean }) {
  if (!loop.params.length) return null
  return (
    <section aria-label="Parameters" className="flex flex-wrap gap-4 rounded-2xl border bg-card p-3 text-sm">
      {loop.params.map((p) => <ParamField key={p.name} deviceId={deviceId} p={p} canEdit={canEdit} />)}
    </section>
  )
}

function ParamField({ deviceId, p, canEdit }: { deviceId: string; p: Loop['params'][number]; canEdit: boolean }) {
  const orgId = useOrgId()
  const qc = useQueryClient()
  const [v, setV] = useState(String(p.value))
  const set = useMutation({
    mutationFn: () => putLoopParam(deviceId, p.name, Number(v)),
    onSuccess: (l) => qc.setQueryData(loopKey(orgId, deviceId), l),
  })
  const id = `param-${p.name}`
  return (
    <form className="flex flex-wrap items-end gap-2" onSubmit={(e) => (e.preventDefault(), set.mutate())}>
      <div className="space-y-1">
        <Label htmlFor={id}>{p.name}</Label>
        <Input id={id} type="number" className="w-28" required min={p.min} max={p.max} value={v} disabled={!canEdit} onChange={(e) => setV(e.target.value)} />
      </div>
      {canEdit && (
        <Button type="submit" size="sm" variant="outline" aria-label={`Set ${p.name}`} disabled={set.isPending}>
          Set
        </Button>
      )}
      {set.error && (
        <Alert variant="error" className="basis-full">
          <AlertDescription>{set.error.message}</AlertDescription>
        </Alert>
      )}
    </form>
  )
}
