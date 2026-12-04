import { useMutation, useQuery, useQueryClient, useSuspenseQuery } from '@tanstack/react-query'
import { devicesQuery } from '@/api/devices'
import { cancelRollout, jobsKey, jobsQuery, progress, rolloutKey, rolloutQuery, rolloutsKey, type Rollout } from '@/api/ota'
import { hasRole, useOrgId, useSession } from '@/app/session'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { Progress } from '@/components/ui/progress'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { useConfirm } from '@/hooks/use-confirm'

export const statusText = (s: string) => s.replace('_', ' ')
const bad = (s: string) => s === 'rolled_back' || s === 'failed'
// Failures read as errors, running work as info, everything else stays neutral.
export const statusVariant = (s: string) => (bad(s) ? 'error' : s === 'running' ? 'info' : 'outline')

export function RolloutProgress({ r }: { r: Rollout }) {
  const { done, total } = progress(r)
  return <Progress className="w-48" label={`${done} of ${total} finished`} value={done} max={total || 1} />
}

export function RolloutPage({ id }: { id: string }) {
  const orgId = useOrgId()
  const qc = useQueryClient()
  const canCancel = hasRole(useSession(), 'operator')
  const { data: r } = useSuspenseQuery(rolloutQuery(orgId, id))
  const { data: jobs } = useSuspenseQuery(jobsQuery(orgId, id))
  const { data: devices } = useQuery(devicesQuery(orgId))
  const name = (d: string) => devices?.find((x) => x.id === d)?.name || d
  const confirm = useConfirm()
  const cancel = useMutation({
    mutationFn: () => cancelRollout(id),
    onSuccess: (x) => {
      qc.setQueryData(rolloutKey(orgId, id), x)
      // Queued jobs became cancelled; no event says so for every one of them.
      void qc.invalidateQueries({ queryKey: jobsKey(orgId, id), exact: true })
      // The list shows the rollout's status and counts.
      void qc.invalidateQueries({ queryKey: rolloutsKey(orgId), exact: true })
    },
  })
  const run = async () =>
    (await confirm.ask({ title: `Cancel the rollout of ${r.version}?`, description: 'Updates already sent still finish.', action: 'Cancel rollout', destructive: true })) &&
    cancel.mutate()

  return (
    <div className="space-y-4">
      {confirm.dialog}
      <div className="flex flex-wrap items-center gap-3">
        <h1 className="font-medium text-2xl">
          Rollout of {r.version} to {r.board}
        </h1>
        <Badge variant={statusVariant(r.status)}>{statusText(r.status)}</Badge>
        {canCancel && r.status === 'running' && (
          <Button size="sm" variant="outline" className="ml-auto" disabled={cancel.isPending} onClick={run}>
            Cancel rollout
          </Button>
        )}
      </div>
      <RolloutProgress r={r} />
      <p className="text-sm text-muted-foreground">
        {Object.entries(r.jobs)
          .map(([s, n]) => `${statusText(s)} ${n}`)
          .join(', ')}
      </p>
      {cancel.isError && (
        <Alert variant="error">
          <AlertDescription>{cancel.error.message}</AlertDescription>
        </Alert>
      )}
      <Card className="overflow-hidden py-0">
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>Device</TableHead>
              <TableHead>From</TableHead>
              <TableHead>Status</TableHead>
              <TableHead>Reason</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {jobs.map((j) => (
              <TableRow key={j.id} className={bad(j.status) ? 'text-destructive' : undefined}>
                <TableCell>{name(j.device_id)}</TableCell>
                <TableCell>{j.from_version || '—'}</TableCell>
                <TableCell>
                  <Badge variant={statusVariant(j.status)}>{statusText(j.status)}</Badge>
                </TableCell>
                <TableCell className="whitespace-normal">{j.reason}</TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </Card>
    </div>
  )
}
