import { useMutation, useQuery, useQueryClient, useSuspenseQuery } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { ackAlert, alertsKey, alertsQuery } from '@/api/alerts'
import { boardOf } from '@/api/boards'
import { commandQuery, useSendCommand } from '@/api/commands'
import { deviceQuery } from '@/api/devices'
import { seriesQuery, telemetryKeysQuery } from '@/api/telemetry'
import { hasRole, useOrgId, useSession } from '@/app/session'
import { fmt } from '@/components/LineChart'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardAction, CardDescription, CardHeader, CardPanel, CardTitle } from '@/components/ui/card'
import { Empty, EmptyHeader, EmptyMedia, EmptyTitle } from '@/components/ui/empty'
import { Input } from '@/components/ui/input'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { Chart, RangeSelect } from '@/features/telemetry/Chart'
import { CircleCheck, Clock, Cpu, Gauge, Inbox, MemoryStick, TriangleAlert, Wifi, type LucideIcon } from 'lucide-react'
import { bytes, duration, metric, When } from '@/lib/format'

type Limit = { min_ms: number; max_ms: number }

// Each tile shows the first of its keys the device has; sys.rssi is what older firmware sent.
const vitals: { keys: string[]; label: string; icon: LucideIcon }[] = [
  { keys: ['sys.loop.cpu'], label: 'CPU load', icon: Cpu },
  { keys: ['sys.mem.free'], label: 'Free memory', icon: MemoryStick },
  { keys: ['sys.net.rssi', 'sys.rssi'], label: 'Wi-Fi signal', icon: Wifi },
  { keys: ['sys.health.up'], label: 'Uptime', icon: Clock },
]
// 6b: groups come from hello.metrics, which the server does not store; show the keys the device has.
const graphs = [
  { label: 'CPU load', keys: ['sys.loop.cpu'] },
  { label: 'Memory', keys: ['sys.mem.free', 'sys.mem.min'] },
  { label: 'Network latency', keys: ['sys.net.rtt', 'sys.net.clat'] },
  { label: 'Wi-Fi signal', keys: ['sys.net.rssi'] },
]
// Stats keys (6b) are drawn by the graphs above; any other key gets a chart of its own.
const statsKey = /^sys\.(task|loop|mem|net|health)\./
const cols = ['avg', 'max', 'ovr', 'per'] as const
/** taskName turns sample_inputs into "Sample inputs". */
const taskName = (n: string) => n.charAt(0).toUpperCase() + n.slice(1).replace(/_/g, ' ')
/** signal names an RSSI the way phones do. */
const signal = (dbm: number) => (dbm >= -55 ? 'Excellent' : dbm >= -67 ? 'Good' : dbm >= -75 ? 'Fair' : 'Weak')

/** HealthPage is one device's vitals, tasks, events and (without Grafana) charts. */
export function HealthPage({ id }: { id: string }) {
  const { data: keys } = useSuspenseQuery(telemetryKeysQuery(useOrgId(), id))
  const charts = !useSession().grafana
  return (
    <div className="space-y-4">
      <Vitals deviceId={id} keys={keys} />
      <div className="grid grid-cols-1 items-start gap-4 lg:grid-cols-5">
        <Tasks deviceId={id} keys={keys} />
        <Events deviceId={id} />
      </div>
      {/* With Grafana the Charts tab draws these. */}
      {charts && <Charts deviceId={id} keys={keys} />}
    </div>
  )
}

/** Vitals shows the latest stats report as tiles; live stats events update them. */
function Vitals({ deviceId, keys }: { deviceId: string; keys: string[] }) {
  const shown = vitals.flatMap((v) => {
    const key = v.keys.find((k) => keys.includes(k))
    return key ? [{ ...v, key }] : []
  })
  const want = [...shown.map((v) => v.key), 'sys.mem.min']
  const { data } = useQuery(seriesQuery(useOrgId(), deviceId, want, 900))
  const last = (k: string) => data?.[want.indexOf(k)]?.points.at(-1)?.v
  if (shown.length === 0) return null
  return (
    <ul aria-label="Vitals" className="grid grid-cols-2 gap-4 lg:grid-cols-4">
      {shown.map(({ key, label, icon: Icon }) => {
        const v = last(key)
        const min = last('sys.mem.min')
        const note = v === undefined ? 'No report in 15 min' : label === 'Wi-Fi signal' ? signal(v) : key === 'sys.mem.free' && min !== undefined ? `Lowest ${bytes(min)}` : ''
        return (
          <Card key={key} render={<li aria-label={label} />} className="gap-1 p-4">
            <span className="flex items-center gap-2 text-muted-foreground text-sm">
              <Icon aria-hidden className="size-4" />
              {label}
            </span>
            <span className="font-medium font-mono text-2xl tabular-nums">{v === undefined ? '—' : metric(key).format(v)}</span>
            <span className="text-muted-foreground text-xs">{note || ' '}</span>
          </Card>
        )
      })}
    </ul>
  )
}

function Tasks({ deviceId, keys }: { deviceId: string; keys: string[] }) {
  const { data: device } = useSuspenseQuery(deviceQuery(useOrgId(), deviceId))
  const canWrite = hasRole(useSession(), 'operator') && device.status !== 'revoked'
  const limits = boardOf(device.board)?.limits?.tasks ?? {}
  const tasks = keys.flatMap((k) => /^sys\.task\.(.+)\.avg$/.exec(k)?.[1] ?? [])
  return (
    <Card className="lg:col-span-3">
      <CardHeader>
        <CardTitle>Tasks</CardTitle>
        <CardDescription>What the device's scheduler runs, from its latest report</CardDescription>
      </CardHeader>
      <CardPanel className="px-0 pb-2">
        {tasks.length === 0 ? (
          <Empty>
            <EmptyHeader>
              <EmptyMedia variant="icon">
                <Gauge />
              </EmptyMedia>
              <EmptyTitle>No task reports yet</EmptyTitle>
            </EmptyHeader>
          </Empty>
        ) : (
          <Table aria-label="Tasks">
            <TableHeader>
              <TableRow>
                <TableHead className="ps-6">Task</TableHead>
                <TableHead title="How long one run takes on average">Avg run</TableHead>
                <TableHead title="The longest single run">Longest run</TableHead>
                <TableHead title="Runs that started late because the previous run was still going">Late runs</TableHead>
                <TableHead title="How often the task is scheduled">Runs every</TableHead>
                <TableHead>
                  <span className="sr-only">Set period</span>
                </TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {tasks.map((n) => (
                <TaskRow key={n} deviceId={deviceId} name={n} limit={canWrite ? limits[n] : undefined} />
              ))}
            </TableBody>
          </Table>
        )}
      </CardPanel>
    </Card>
  )
}

/** TaskRow shows a task's latest report; live stats events append to its series. */
function TaskRow({ deviceId, name, limit }: { deviceId: string; name: string; limit?: Limit }) {
  // ponytail: one request per task; fetch all task keys in one call if devices run many tasks.
  const { data } = useQuery(seriesQuery(useOrgId(), deviceId, cols.map((c) => `sys.task.${name}.${c}`), 900))
  const last = cols.map((_, i) => data?.[i]?.points.at(-1)?.v)
  return (
    <TableRow>
      <TableHead scope="row" title={name} className="ps-6 font-medium text-foreground">
        {taskName(name)}
      </TableHead>
      {last.map((v, i) => (
        <TableCell key={cols[i]} className={cols[i] === 'ovr' && v ? 'text-destructive' : 'tabular-nums'}>
          {v === undefined ? '—' : cols[i] === 'ovr' ? (v ? fmt(v) : 'none') : duration(cols[i] === 'per' ? v : v / 1000)}
        </TableCell>
      ))}
      <TableCell>{limit && <PeriodControl deviceId={deviceId} name={name} limit={limit} />}</TableCell>
    </TableRow>
  )
}

/** PeriodControl sets task.<name>.period within the board profile's bounds and shows the outcome. */
function PeriodControl({ deviceId, name, limit }: { deviceId: string; name: string; limit: Limit }) {
  const orgId = useOrgId()
  const send = useSendCommand(deviceId)
  const [cmdId, setCmdId] = useState('')
  const { data: cmd } = useQuery({ ...commandQuery(orgId, deviceId, cmdId), enabled: cmdId !== '' })
  const submit = (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault()
    // Native min/max; the firmware rejects out_of_range anyway.
    if (!e.currentTarget.reportValidity()) return
    const v = Number(new FormData(e.currentTarget).get('v'))
    send.mutate({ name: 'config.set', args: { k: `task.${name}.period`, v } }, { onSuccess: (c) => setCmdId(c.id) })
  }
  // No stored desired config yet (6b), so an expired config.set is simply lost.
  const outcome =
    !cmd || cmd.status === 'pending'
      ? ''
      : cmd.status === 'ok'
        ? 'applied'
        : cmd.status === 'expired'
          ? 'expired: the device was offline'
          : `${cmd.status}: ${cmd.reason?.replace(/_/g, ' ') || 'no reason given'}`
  return (
    <form onSubmit={submit} noValidate className="flex flex-wrap items-center gap-2 py-1">
      <div className="flex shrink-0 items-center gap-2">
        <Input
          name="v"
          type="number"
          required
          min={limit.min_ms}
          max={limit.max_ms}
          aria-label={`Period of ${taskName(name)} (ms)`}
          title={`Between ${duration(limit.min_ms)} and ${duration(limit.max_ms)}`}
          placeholder={`${limit.min_ms}–${limit.max_ms}`}
          className="w-36"
        />
        <span className="text-muted-foreground">ms</span>
        <Button size="sm" variant="outline" type="submit">
          Set
        </Button>
      </div>
      {outcome && (
        <Alert variant={cmd?.status === 'ok' ? 'success' : 'error'} role="status" className="basis-full">
          <AlertDescription>{outcome}</AlertDescription>
        </Alert>
      )}
      {send.isError && (
        <Alert variant="error" className="basis-full">
          <AlertDescription>{send.error.message}</AlertDescription>
        </Alert>
      )}
    </form>
  )
}

/** Events is the device's alert timeline, open alerts flagged. */
function Events({ deviceId }: { deviceId: string }) {
  const orgId = useOrgId()
  const qc = useQueryClient()
  const canAck = hasRole(useSession(), 'operator')
  const { data: alerts = [] } = useQuery(alertsQuery(orgId, deviceId))
  const ack = useMutation({
    mutationFn: ackAlert,
    // The live `alert` event does the same; this covers a dropped socket.
    onSuccess: () => qc.invalidateQueries({ queryKey: alertsKey(orgId, deviceId) }),
  })
  const open = alerts.filter((a) => !a.acked_at).length
  return (
    <Card className="lg:col-span-2">
      <CardHeader>
        <CardTitle render={<h2 />}>Events</CardTitle>
        <CardDescription>Alerts raised for this device</CardDescription>
        {open > 0 && (
          <CardAction>
            <Badge variant="warning">{open} open</Badge>
          </CardAction>
        )}
      </CardHeader>
      <CardPanel className="px-0 pb-2">
        {alerts.length === 0 ? (
          <Empty>
            <EmptyHeader>
              <EmptyMedia variant="icon">
                <Inbox />
              </EmptyMedia>
              <EmptyTitle>No events</EmptyTitle>
            </EmptyHeader>
          </Empty>
        ) : (
          <ol className="max-h-96 divide-y overflow-y-auto text-sm">
            {alerts.map((a) => (
              <li key={a.id} className="flex items-start gap-3 px-6 py-3">
                {a.acked_at ? (
                  <CircleCheck aria-hidden className="mt-0.5 size-4 shrink-0 text-muted-foreground" />
                ) : (
                  <TriangleAlert aria-hidden className="mt-0.5 size-4 shrink-0 text-warning" />
                )}
                <div className="min-w-0 flex-1">
                  <p className={a.acked_at ? 'text-muted-foreground' : 'font-medium'}>{a.message}</p>
                  <p className="text-muted-foreground text-xs">
                    {a.kind.replace(/_/g, ' ')} · <When at={a.created_at} />
                  </p>
                </div>
                {a.acked_at ? (
                  <Badge variant="secondary">acknowledged</Badge>
                ) : (
                  canAck && (
                    <Button size="sm" variant="outline" aria-label={`Acknowledge ${a.message}`} onClick={() => ack.mutate(a.id)}>
                      Acknowledge
                    </Button>
                  )
                )}
              </li>
            ))}
          </ol>
        )}
        {ack.isError && (
          <Alert variant="error" className="mx-6 mt-2 w-auto">
            <AlertDescription>{ack.error.message}</AlertDescription>
          </Alert>
        )}
      </CardPanel>
    </Card>
  )
}

/** Charts draws the stats graphs and every other key; only shown without Grafana. */
function Charts({ deviceId, keys }: { deviceId: string; keys: string[] }) {
  const [range, setRange] = useState(3600)
  // ponytail: the first 10 other keys (the API's per-request cap), one chart each; add a key picker when devices send more.
  const shown = [
    ...graphs.map((g) => ({ ...g, keys: g.keys.filter((k) => keys.includes(k)) })).filter((g) => g.keys.length > 0),
    ...keys.filter((k) => !statsKey.test(k)).slice(0, 10).map((k) => ({ label: metric(k).label, keys: [k] })),
  ]
  if (shown.length === 0) return null
  return (
    <section aria-labelledby="charts" className="space-y-3">
      <div className="flex items-center justify-between gap-3">
        <h2 id="charts" className="font-heading font-medium text-lg">
          Charts
        </h2>
        <RangeSelect value={range} onChange={setRange} />
      </div>
      <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
        {shown.map((g) => (
          <Chart key={g.keys.join()} deviceId={deviceId} keys={g.keys} range={range} label={g.label} />
        ))}
      </div>
    </section>
  )
}
