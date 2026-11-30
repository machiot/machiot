import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useState } from 'react'
import { ApiError } from '@/api/client'
import { useCommandResult, useSendCommand } from '@/api/commands'
import { useDetach, useSetStream } from '@/api/i2c'
import { seriesQuery } from '@/api/telemetry'
import { useOrgId, useSession } from '@/app/session'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardAction, CardDescription, CardHeader, CardPanel, CardTitle } from '@/components/ui/card'
import { Gauge } from 'lucide-react'
import { NativeSelect } from '@/components/ui/native-select'
import { intervals, jobLimit, periodLabel, ranges, readOps, streamKeys, volts } from './ads1115'
import { addrHex } from './chips'

type Props = { deviceId: string; addr: number; on: boolean; canWrite: boolean; streamMs: number | null; range: number }

/** AdcCard reads A0-A3 of the ADS1115 at addr on demand, and starts, stops, tunes and shows its stream. */
export function AdcCard({ deviceId, addr, on, canWrite, streamMs, range }: Props) {
  // Seeded from the attached row. Turning the stream on saves both; while streaming each change saves at once.
  const [pga, setPga] = useState(range)
  const [period, setPeriod] = useState(streamMs ?? 1000)
  const [read, setRead] = useState({ id: '', pga: 1 })
  const send = useSendCommand(deviceId)
  const detach = useDetach(deviceId)
  const stream = useSetStream(deviceId, addr)
  const out = useCommandResult(deviceId, read.id)
  const streaming = streamMs !== null
  const keys = streamKeys(addr)
  // The last 2 minutes of each channel (a 60 s stream has a value on load), then each live sample:
  // applyEvent appends the telemetry event to this query. No request while not streaming.
  const { data } = useQuery(seriesQuery(useOrgId(), deviceId, streaming ? keys : [], 120))
  const grafana = useSession().grafana
  const r = (out?.status === 'ok' && (out.result as { r?: string[] } | undefined)?.r) || undefined
  const vs: (number | undefined)[] = streaming
    ? keys.map((_, ch) => data?.[ch]?.points.at(-1)?.v)
    : r
      ? volts(r, read.pga)
      : Array<undefined>(4).fill(undefined)
  const full = ranges[streaming ? range : read.pga]
  const busy = !on || send.isPending || out?.status === 'pending'
  const err = stream.error ?? send.error ?? detach.error
  const failed = err instanceof ApiError && err.code === 'job_limit' ? jobLimit : err?.message
  // A period set through the API that the list lacks still shows as itself.
  const shownPeriod = streamMs ?? period
  const periods = intervals.includes(shownPeriod) ? intervals : [...intervals, shownPeriod].sort((a, b) => a - b)
  const name = `ADS1115 ${addrHex(addr)}`
  return (
    <Card role="region" aria-label={name}>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <Gauge aria-hidden className="size-4 text-muted-foreground" />
          {name}
          {streamMs !== null && <Badge variant="info">{`streaming · ${periodLabel(streamMs)}`}</Badge>}
        </CardTitle>
        <CardDescription>Four 16-bit inputs against GND, read on demand or streamed to telemetry.</CardDescription>
        {canWrite && (
          <CardAction>
            <Button size="sm" variant="destructive-outline" disabled={detach.isPending} onClick={() => detach.mutate(addr)}>
              Detach
            </Button>
          </CardAction>
        )}
      </CardHeader>
      <CardPanel className="space-y-3 text-sm">
        {/* Dashed tiles until the first value; the bar is each value against the range it was taken at. */}
        <dl className="grid grid-cols-2 gap-2 sm:grid-cols-4" aria-label={vs.some((v) => v !== undefined) ? 'Channels' : undefined}>
          {vs.map((v, ch) => (
            <div key={ch} className={v === undefined ? 'rounded-xl border border-dashed bg-muted/30 p-3' : 'rounded-xl border bg-card p-3'}>
              <dt className="font-medium text-muted-foreground text-xs">{`A${ch}`}</dt>
              <dd className="font-mono font-semibold text-lg tabular-nums">{v === undefined ? '—' : `${v.toFixed(4)} V`}</dd>
              <div className="mt-2 h-1.5 overflow-hidden rounded-full bg-muted" aria-hidden>
                {v !== undefined && (
                  <div className="h-full rounded-full bg-violet-500" style={{ width: `${Math.max(0, Math.min(100, (v / full) * 100))}%` }} />
                )}
              </div>
            </div>
          ))}
        </dl>
        {streaming && grafana && (
          <Link to="/devices/$id/charts" params={{ id: deviceId }} className="inline-block text-primary text-sm hover:underline">
            Open in Charts
          </Link>
        )}
        {canWrite && (
          <div className="flex flex-wrap items-center gap-2 border-t pt-3">
            <label className="flex items-center gap-2 font-medium">
              <input
                type="checkbox"
                role="switch"
                className="size-4 accent-primary"
                checked={streaming}
                disabled={!on || stream.isPending}
                onChange={(e) => stream.mutate(e.target.checked ? { stream_ms: period, range: pga } : { stream_ms: null })}
              />
              Stream
            </label>
            <NativeSelect
              aria-label="Interval"
              value={shownPeriod} // while streaming the server's value, so a refused change snaps back
              disabled={stream.isPending}
              onChange={(e) => {
                const ms = Number(e.target.value)
                setPeriod(ms)
                if (streaming) stream.mutate({ stream_ms: ms })
              }}
            >
              {periods.map((ms) => (
                <option key={ms} value={ms}>
                  {periodLabel(ms)}
                </option>
              ))}
            </NativeSelect>
            <NativeSelect
              aria-label="Range"
              value={streaming ? range : pga}
              disabled={stream.isPending}
              onChange={(e) => {
                const p = Number(e.target.value)
                setPga(p)
                if (streaming) stream.mutate({ range: p })
              }}
            >
              {ranges.map((fs, i) => (
                <option key={fs} value={i}>{`±${fs} V`}</option>
              ))}
            </NativeSelect>
            <Button
              size="sm"
              disabled={busy || streaming}
              onClick={() => send.mutate({ name: 'i2c.xfer', args: readOps(addr, pga) }, { onSuccess: (c) => setRead({ id: c.id, pga }) })}
            >
              Read
            </Button>
          </div>
        )}
        {canWrite && !on && <p className="text-muted-foreground">Enable the bus to read or stream the ADC.</p>}
        {canWrite && streaming && <p className="text-muted-foreground">Read is off while the chip streams.</p>}
        {out?.status === 'pending' && <p className="text-muted-foreground">Reading…</p>}
        {out && out.status !== 'pending' && out.status !== 'ok' && (
          <Alert variant="error" role="status">
            <AlertDescription>{`${out.status}: ${out.reason || 'no reason given'}`}</AlertDescription>
          </Alert>
        )}
        {failed && (
          <Alert variant="error">
            <AlertDescription>{failed}</AlertDescription>
          </Alert>
        )}
      </CardPanel>
    </Card>
  )
}
