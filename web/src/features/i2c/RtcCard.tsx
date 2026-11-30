import { useState } from 'react'
import { useCommandResult, useSendCommand } from '@/api/commands'
import { useDetach } from '@/api/i2c'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardAction, CardDescription, CardHeader, CardPanel, CardTitle } from '@/components/ui/card'
import { Clock } from 'lucide-react'
import { addrHex, failure } from './chips'
import { decode, readOps, setOps } from './ds3231'

type Props = { deviceId: string; addr: number; on: boolean; canWrite: boolean }

const pad = (n: number) => String(n).padStart(2, '0')
const stamp = (d: Date) => `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`

/** RtcCard reads and sets the DS3231 at addr. */
export function RtcCard({ deviceId, addr, on, canWrite }: Props) {
  const [read, setRead] = useState({ id: '', at: 0 })
  const [set, setSet] = useState('')
  const send = useSendCommand(deviceId)
  const detach = useDetach(deviceId)
  const out = useCommandResult(deviceId, read.id)
  const setOut = useCommandResult(deviceId, set)
  const r = (out?.status === 'ok' && (out.result as { r?: string[] } | undefined)?.r?.[0]) || undefined
  const rtc = r ? decode(r) : undefined
  // Against the moment Read was pressed, so a round trip shows as up to a second behind.
  const drift = rtc ? Math.round((rtc.time.getTime() - read.at) / 1000) : undefined
  const busy = !on || send.isPending || out?.status === 'pending' || setOut?.status === 'pending'
  const doRead = () => send.mutate({ name: 'i2c.xfer', args: readOps(addr) }, { onSuccess: (c) => setRead({ id: c.id, at: Date.now() }) })
  const failed = send.error ?? detach.error
  const name = `DS3231 ${addrHex(addr)}`
  const tiles = [
    ['Time', rtc && stamp(rtc.time)],
    ['Temperature', rtc && `${rtc.celsius.toFixed(2)} °C`],
    ['Drift', drift === undefined ? undefined : `${drift > 0 ? '+' : ''}${drift} s`],
  ] as const
  return (
    <Card role="region" aria-label={name}>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <Clock aria-hidden className="size-4 text-muted-foreground" />
          {name}
        </CardTitle>
        <CardDescription>Real-time clock, in this browser's local time.</CardDescription>
        {canWrite && (
          <CardAction>
            <Button size="sm" variant="destructive-outline" disabled={detach.isPending} onClick={() => detach.mutate(addr)}>
              Detach
            </Button>
          </CardAction>
        )}
      </CardHeader>
      <CardPanel className="space-y-3 text-sm">
        <dl className="grid gap-2 sm:grid-cols-3" aria-label={rtc ? 'Clock' : undefined}>
          {tiles.map(([label, v]) => (
            <div key={label} className={v === undefined ? 'rounded-xl border border-dashed bg-muted/30 p-3' : 'rounded-xl border bg-card p-3'}>
              <dt className="font-medium text-muted-foreground text-xs">{label}</dt>
              <dd className="font-mono font-semibold text-lg tabular-nums">{v ?? '—'}</dd>
            </div>
          ))}
        </dl>
        {rtc?.stopped && (
          <Alert variant="warning" role="status">
            <AlertDescription>The oscillator stopped since the clock was set: the time is not to be trusted. Set it.</AlertDescription>
          </Alert>
        )}
        {canWrite && (
          <div className="flex flex-wrap items-center gap-2 border-t pt-3">
            <Button size="sm" disabled={busy} onClick={doRead}>
              Read
            </Button>
            <Button
              size="sm"
              variant="outline"
              disabled={busy}
              onClick={() => send.mutate({ name: 'i2c.xfer', args: setOps(addr, new Date()) }, { onSuccess: (c) => setSet(c.id) })}
            >
              Set to this browser's time
            </Button>
            {setOut?.status === 'ok' && <Badge variant="success">Set</Badge>}
          </div>
        )}
        {canWrite && !on && <p className="text-muted-foreground">Enable the bus to use the clock.</p>}
        {[failure(out), failure(setOut), failed?.message].filter(Boolean).map((m) => (
          <Alert key={m} variant="error" role="status">
            <AlertDescription>{m}</AlertDescription>
          </Alert>
        ))}
      </CardPanel>
    </Card>
  )
}
