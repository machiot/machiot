import { useMutation, useQueryClient, useSuspenseQuery } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { Cpu } from 'lucide-react'
import { useState } from 'react'
import { ApiError } from '@/api/client'
import { devicesQuery } from '@/api/devices'
import { createRollout, firmwareQuery, rolloutsKey } from '@/api/ota'
import { hasRole, useOrgId, useSession } from '@/app/session'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardPanel } from '@/components/ui/card'
import { Checkbox } from '@/components/ui/checkbox'
import { Empty, EmptyHeader, EmptyMedia, EmptyTitle } from '@/components/ui/empty'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { bytes, dateTime, version } from '@/lib/format'
import { useConfirm } from '@/hooks/use-confirm'

const why = (e: Error) =>
  e instanceof ApiError && e.code === 'no_devices' ? 'Every device is already on this version or updating.' : e.message

export function FirmwarePage({ id }: { id: string }) {
  const orgId = useOrgId()
  const qc = useQueryClient()
  const navigate = useNavigate()
  const canRoll = hasRole(useSession(), 'operator')
  const { data: images } = useSuspenseQuery(firmwareQuery(orgId))
  const { data: devices } = useSuspenseQuery(devicesQuery(orgId))
  const [picked, setPicked] = useState<string[]>([])
  const confirm = useConfirm()
  const start = useMutation({
    mutationFn: (ids: string[]) => createRollout(id, ids),
    onSuccess: (r) => {
      void qc.invalidateQueries({ queryKey: rolloutsKey(orgId), exact: true })
      void navigate({ to: '/ota/rollouts/$id', params: { id: r.id } })
    },
  })

  const fw = images.find((f) => f.id === id)
  if (!fw)
    return (
      <Alert variant="error">
        <AlertDescription>No such image.</AlertDescription>
      </Alert>
    )
  // The server targets the same set when no devices are named (6d).
  const fleet = devices.filter((d) => d.board === fw.board && d.status === 'active')
  const toggle = (d: string) => setPicked((p) => (p.includes(d) ? p.filter((x) => x !== d) : [...p, d]))
  const run = async () => {
    const n = picked.length
    const who = n ? `${n} ${fw.board} device${n === 1 ? '' : 's'}` : `every ${fw.board} device`
    if (await confirm.ask({ title: `Update ${who} to ${fw.version}?`, action: 'Update' })) start.mutate(picked)
  }

  return (
    <div className="space-y-4">
      {confirm.dialog}
      <h1 className="font-medium text-2xl">
        {fw.board} {fw.version}
      </h1>
      <Card>
        <CardPanel>
          <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1 text-sm">
            <dt className="text-muted-foreground">Size</dt>
            <dd>{bytes(fw.size)}</dd>
            <dt className="text-muted-foreground">SHA-256</dt>
            <dd className="break-all font-mono">{fw.sha256}</dd>
            <dt className="text-muted-foreground">Uploaded</dt>
            <dd>{dateTime(fw.created_at)}</dd>
          </dl>
        </CardPanel>
      </Card>
      <section aria-labelledby="targets" className="space-y-2">
        <h2 id="targets" className="font-medium">
          Devices
        </h2>
        {fleet.length === 0 ? (
          <Empty className="rounded-xl border border-dashed">
            <EmptyHeader>
              <EmptyMedia variant="icon">
                <Cpu />
              </EmptyMedia>
              <EmptyTitle>No active {fw.board} device</EmptyTitle>
            </EmptyHeader>
          </Empty>
        ) : (
          <Card className="overflow-hidden py-0">
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>
                    <span className="sr-only">Select</span>
                  </TableHead>
                  <TableHead>Name</TableHead>
                  <TableHead>Firmware</TableHead>
                  <TableHead>Online</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {fleet.map((d) => (
                  <TableRow key={d.id}>
                    <TableCell>
                      {canRoll && d.fw_version !== fw.version && (
                        <Checkbox
                          aria-label={`Select ${d.name || d.id}`}
                          checked={picked.includes(d.id)}
                          onCheckedChange={() => toggle(d.id)}
                        />
                      )}
                    </TableCell>
                    <TableCell>{d.name || d.id}</TableCell>
                    <TableCell title={d.fw_version}>{d.fw_version ? version(d.fw_version) : '—'}</TableCell>
                    <TableCell>
                      <Badge variant={d.online ? 'success' : 'outline'}>{d.online ? 'online' : 'offline'}</Badge>
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </Card>
        )}
      </section>
      {canRoll && (
        <Button disabled={fleet.length === 0 || start.isPending} onClick={run}>
          {picked.length ? `Roll out to ${picked.length} selected` : 'Roll out to every device'}
        </Button>
      )}
      {start.isError && (
        <Alert variant="error">
          <AlertDescription>{why(start.error)}</AlertDescription>
        </Alert>
      )}
      <p className="text-sm text-muted-foreground">
        Offline devices update when they come back. A device that fails to boot the image rolls back by itself.
      </p>
    </div>
  )
}
