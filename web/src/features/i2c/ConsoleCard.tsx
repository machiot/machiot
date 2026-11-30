import { useState, type FormEvent } from 'react'
import { useCommandResult, useSendCommand, type Outcome } from '@/api/commands'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Card, CardDescription, CardHeader, CardPanel, CardTitle } from '@/components/ui/card'
import { Terminal } from 'lucide-react'
import { cn } from '@/lib/utils'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { addrHex, parseAddr, parseHex, showBytes } from './chips'

const MAX_READ = 128 // also max_xfer on both boards

/** outcome is a transfer's reads as hex and ASCII, or why it failed. */
export function outcome(out: Outcome | undefined): string {
  if (!out || out.status === 'pending') return 'pending'
  const d = out.result as { r?: string[]; op?: number } | undefined
  if (out.status === 'ok') return d?.r?.length ? d.r.map(showBytes).join('  ') : 'ok'
  const at = d?.op !== undefined ? ` at op ${d.op}` : ''
  return `${out.status}: ${out.reason || 'no reason given'}${at}`
}

type Sent = { id: string; at: Date; sent: string }

/** ConsoleCard sends one raw i2c.xfer at a time; the history lives for this visit only. */
export function ConsoleCard({ deviceId, on, canWrite }: { deviceId: string; on: boolean; canWrite: boolean }) {
  const send = useSendCommand(deviceId)
  const [addr, setAddr] = useState('3C')
  const [bytes, setBytes] = useState('')
  const [count, setCount] = useState(0)
  const [problem, setProblem] = useState('')
  const [history, setHistory] = useState<Sent[]>([])

  const submit = (e: FormEvent) => {
    e.preventDefault()
    const a = parseAddr(addr)
    const w = parseHex(bytes)
    if (w === undefined) return setProblem('Write bytes must be pairs of hex digits.')
    if (!w && count === 0) return setProblem('Nothing to send: add bytes or a read count.')
    if (a === undefined) return setProblem('Address must be hex from 08 to 77.')
    setProblem('')
    const ops = [...(w ? [{ w }] : []), ...(count > 0 ? [{ r: count }] : [])]
    const sent = [addrHex(a), w && `write ${w}`, count > 0 && `read ${count}`].filter(Boolean).join(' · ')
    send.mutate(
      { name: 'i2c.xfer', args: { a, ops } },
      { onSuccess: (c) => setHistory((h) => [{ id: c.id, at: new Date(), sent }, ...h]) },
    )
  }

  return (
    <Card role="region" aria-label="Console">
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <Terminal aria-hidden className="size-4 text-muted-foreground" />
          Console
        </CardTitle>
        <CardDescription>Write and read raw bytes at one address.</CardDescription>
      </CardHeader>
      <CardPanel className="space-y-3 text-sm">
        {canWrite && (
          <form onSubmit={submit} className="grid gap-3 sm:grid-cols-[5rem_1fr_6rem_auto] sm:items-end">
            <div className="grid gap-1">
              <Label htmlFor="i2c-addr">Address</Label>
              <Input id="i2c-addr" className="font-mono" value={addr} onChange={(e) => setAddr(e.target.value)} />
            </div>
            <div className="grid gap-1">
              <Label htmlFor="i2c-write">Write bytes (hex)</Label>
              <Input id="i2c-write" className="font-mono" placeholder="00 AE" value={bytes} onChange={(e) => setBytes(e.target.value)} />
            </div>
            <div className="grid gap-1">
              <Label htmlFor="i2c-read">Read count</Label>
              <Input
                id="i2c-read"
                type="number"
                min={0}
                max={MAX_READ}
                value={count}
                onChange={(e) => setCount(Math.min(MAX_READ, Math.max(0, Math.trunc(Number(e.target.value) || 0))))}
              />
            </div>
            <Button type="submit" size="sm" disabled={!on || send.isPending}>
              Send
            </Button>
          </form>
        )}
        {!on && <p className="text-muted-foreground">Enable the bus to send.</p>}
        {problem && (
          <Alert variant="error">
            <AlertDescription>{problem}</AlertDescription>
          </Alert>
        )}
        {send.isError && (
          <Alert variant="error">
            <AlertDescription>{send.error.message}</AlertDescription>
          </Alert>
        )}
        {history.length > 0 && (
          <ol aria-label="History" className="max-h-72 divide-y overflow-y-auto rounded-lg border bg-muted/40 font-mono text-xs">
            {history.map((s) => (
              <HistoryRow key={s.id} deviceId={deviceId} entry={s} />
            ))}
          </ol>
        )}
      </CardPanel>
    </Card>
  )
}

function HistoryRow({ deviceId, entry }: { deviceId: string; entry: Sent }) {
  const out = useCommandResult(deviceId, entry.id)
  return (
    <li className="grid gap-0.5 px-3 py-2">
      <span className="flex gap-2">
        <span className="text-muted-foreground">{entry.at.toLocaleTimeString()}</span>
        <span>{entry.sent}</span>
      </span>
      <span className={cn(out && out.status !== 'ok' && out.status !== 'pending' ? 'text-destructive' : 'text-success-foreground')}>
        {outcome(out)}
      </span>
    </li>
  )
}
