import { useQueryClient, useSuspenseQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useState } from 'react'
import { sendCommand } from '@/api/commands'
import { boardOf } from '@/api/boards'
import { devicesKey, devicesQuery, revokeDevice, type Device } from '@/api/devices'
import { hasRole, useSession } from '@/app/session'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { Checkbox } from '@/components/ui/checkbox'
import { Empty, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from '@/components/ui/empty'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { NativeSelect } from '@/components/ui/native-select'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { Cpu } from 'lucide-react'
import { Presence } from './Presence'
import { version, When } from '@/lib/format'
import { useConfirm } from '@/hooks/use-confirm'

export type StatusFilter = 'all' | 'online' | 'offline' | 'revoked'

export function matches(d: Device, q: string, status: StatusFilter, board: string): boolean {
  const s = d.status === 'revoked' ? 'revoked' : d.online ? 'online' : 'offline'
  const text = `${d.name} ${d.id} ${d.fw_version}`.toLowerCase()
  return (status === 'all' || status === s) && (!board || d.board === board) && text.includes(q.trim().toLowerCase())
}

function lastSeen(d: Device) {
  if (d.online) return 'now'
  return d.last_seen ? <When at={d.last_seen} /> : 'never'
}

// ponytail: filters live in component state and the list is filtered in the browser;
// move them to search params and the server when a fleet outgrows one reply.
export function FleetPage() {
  const session = useSession()
  const orgId = session.user.org_id
  const canOperate = hasRole(session, 'operator')
  const canAdmin = hasRole(session, 'admin')
  const qc = useQueryClient()
  const { data: devices } = useSuspenseQuery(devicesQuery(orgId))
  const [q, setQ] = useState('')
  const [status, setStatus] = useState<StatusFilter>('online')
  const [board, setBoard] = useState('')
  const [picked, setPicked] = useState<Set<string>>(new Set())
  const confirm = useConfirm()
  const [busy, setBusy] = useState(false)
  const [note, setNote] = useState('')
  const boardIds = [...new Set(devices.map((d) => d.board))].sort()
  const shown = devices.filter((d) => matches(d, q, status, board))
  const chosen = shown.filter((d) => picked.has(d.id) && d.status !== 'revoked')
  const toggle = (id: string) =>
    setPicked((s) => {
      const n = new Set(s)
      if (!n.delete(id)) n.add(id)
      return n
    })

  // ponytail: one request per device, all at once; add a bulk endpoint when fleets reach hundreds.
  async function bulk(verb: string, run: (id: string) => Promise<unknown>) {
    const n = chosen.length
    if (!(await confirm.ask({ title: `${verb} ${n} device${n === 1 ? '' : 's'}?`, action: verb, destructive: verb === 'Revoke' }))) return
    setBusy(true)
    const res = await Promise.allSettled(chosen.map((d) => run(d.id)))
    const failed = res.filter((r) => r.status === 'rejected').length
    setNote(failed ? `${verb}: ${failed} of ${n} failed.` : `${verb}: done for ${n}.`)
    setPicked(new Set())
    setBusy(false)
    void qc.invalidateQueries({ queryKey: devicesKey(orgId), exact: true })
  }

  return (
    <section className="space-y-4">
      {confirm.dialog}
      <div className="flex items-center gap-3">
        <div>
          <h1 className="font-medium text-2xl">Devices</h1>
          <p className="text-muted-foreground text-sm">{devices.length} in this organisation, {devices.filter((d) => d.online).length} online</p>
        </div>
        {canAdmin && (
          <Button render={<Link to="/devices/new" />} size="sm" className="ml-auto">
            Add device
          </Button>
        )}
      </div>
      <div className="flex flex-wrap items-end gap-3">
        <div className="grid min-w-56 gap-1.5">
          <Label htmlFor="fleet-q">Search</Label>
          <Input id="fleet-q" type="search" placeholder="Name, ID or firmware" value={q} onChange={(e) => setQ(e.target.value)} />
        </div>
        <div className="grid gap-1.5">
          <Label htmlFor="fleet-status">Status</Label>
          <NativeSelect id="fleet-status" value={status} onChange={(e) => setStatus(e.target.value as StatusFilter)}>
            <option value="all">All</option>
            <option value="online">Online</option>
            <option value="offline">Offline</option>
            <option value="revoked">Revoked</option>
          </NativeSelect>
        </div>
        <div className="grid gap-1.5">
          <Label htmlFor="fleet-board">Board</Label>
          <NativeSelect id="fleet-board" value={board} onChange={(e) => setBoard(e.target.value)}>
            <option value="">All boards</option>
            {boardIds.map((b) => (
              <option key={b} value={b}>
                {boardOf(b)?.name ?? b}
              </option>
            ))}
          </NativeSelect>
        </div>
      </div>
      {canOperate && (
        <div role="toolbar" aria-label="Selected devices" className="flex flex-wrap items-center gap-2 text-sm">
          <span className="text-muted-foreground">{chosen.length} selected</span>
          <Button size="sm" variant="outline" disabled={!chosen.length || busy} onClick={() => void bulk('Reboot', (id) => sendCommand(id, { name: 'reboot' }))}>
            Reboot
          </Button>
          {canAdmin && (
            <Button size="sm" variant="destructive-outline" disabled={!chosen.length || busy} onClick={() => void bulk('Revoke', revokeDevice)}>
              Revoke
            </Button>
          )}
          <span role="status">{note}</span>
        </div>
      )}
      {shown.length === 0 ? (
        <Empty className="rounded-xl border border-dashed">
          <EmptyHeader>
            <EmptyMedia variant="icon"><Cpu /></EmptyMedia>
            <EmptyTitle>{!devices.length ? 'No devices yet' : status === 'online' && !q && !board ? 'No device is online' : 'No device matches'}</EmptyTitle>
            <EmptyDescription>{devices.length ? 'Try another search or filter' : 'Add a device to see it here'}</EmptyDescription>
          </EmptyHeader>
        </Empty>
      ) : (
        <Card className="overflow-hidden py-0">
          <Table>
            <TableHeader>
              <TableRow>
                {canOperate && (
                  <TableHead>
                    <Checkbox
                      aria-label="Select all shown"
                      checked={shown.length > 0 && shown.every((d) => picked.has(d.id))}
                      onCheckedChange={(on) => setPicked(on ? new Set(shown.map((d) => d.id)) : new Set())}
                    />
                  </TableHead>
                )}
                <TableHead>Name</TableHead>
                <TableHead>Status</TableHead>
                <TableHead>Board</TableHead>
                <TableHead>Firmware</TableHead>
                <TableHead>Last seen</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {shown.map((d) => (
                <TableRow key={d.id}>
                  {canOperate && (
                    <TableCell>
                      <Checkbox aria-label={`Select ${d.name || d.id}`} checked={picked.has(d.id)} onCheckedChange={() => toggle(d.id)} />
                    </TableCell>
                  )}
                  <TableCell>
                    <Link to="/devices/$id/pins" params={{ id: d.id }} className="font-medium underline-offset-4 hover:underline">
                      {d.name || d.id}
                    </Link>
                  </TableCell>
                  <TableCell><Presence device={d} /></TableCell>
                  <TableCell>{boardOf(d.board)?.name ?? d.board}</TableCell>
                  <TableCell title={d.fw_version}>{d.fw_version ? version(d.fw_version) : '—'}</TableCell>
                  <TableCell className="whitespace-nowrap">{lastSeen(d)}</TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </Card>
      )}
    </section>
  )
}
