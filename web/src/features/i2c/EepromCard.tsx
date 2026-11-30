import { useEffect, useState, type FormEvent } from 'react'
import { useCommandResult, useCommandResults, useSendCommand } from '@/api/commands'
import { useDetach } from '@/api/i2c'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardAction, CardDescription, CardHeader, CardPanel, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { NativeSelect } from '@/components/ui/native-select'
import { MemoryStick } from 'lucide-react'
import { dump, MAX_READ, PARTS, readAllOps, readOps, SIZE, textHex, writeOps } from './at24c32'
import { addrHex, failure, parseHex } from './chips'

// ponytail: fixed pause between parts; raise it if a slow bus or board still NACKs.
const GAP_MS = 100

type Props = { deviceId: string; addr: number; on: boolean; canWrite: boolean }

/** parseAt reads a memory address in hex; undefined outside the chip. */
function parseAt(s: string): number | undefined {
  const t = s.trim().replace(/^0x/i, '')
  const n = /^[0-9a-f]{1,4}$/i.test(t) ? parseInt(t, 16) : NaN
  return n < SIZE ? n : undefined
}

/** EepromCard reads and writes the AT24C32 at addr. */
export function EepromCard({ deviceId, addr, on, canWrite }: Props) {
  const [at, setAt] = useState('0000')
  const [count, setCount] = useState(64)
  const [mode, setMode] = useState<'text' | 'hex'>('text')
  const [data, setData] = useState('')
  const [problem, setProblem] = useState('')
  // A read is one command, or PARTS for the whole chip: each sent once the one before is ok, GAP_MS later.
  const [read, setRead] = useState({ ids: [] as string[], at: 0, parts: 1 })
  const [wrote, setWrote] = useState('')
  const send = useSendCommand(deviceId)
  const detach = useDetach(deviceId)
  const outs = useCommandResults(deviceId, read.ids)
  const writeOut = useCommandResult(deviceId, wrote)
  const ok = outs.filter((o) => o?.status === 'ok').length
  const failed = outs.some((o) => o && o.status !== 'ok' && o.status !== 'pending')
  const r = ok === read.parts ? outs.flatMap((o) => (o?.result as { r?: string[] } | undefined)?.r ?? []).join('') : undefined
  const reading = read.ids.length > 0 && ok < read.parts && !failed && !send.isError
  const busy = !on || send.isPending || reading || writeOut?.status === 'pending'
  const sendPart = (n: number) =>
    send.mutate({ name: 'i2c.xfer', args: readAllOps(addr)[n] }, { onSuccess: (c) => setRead((p) => ({ ...p, ids: [...p.ids, c.id] })) })
  const lastOk = outs.at(-1)?.status === 'ok'
  useEffect(() => {
    if (read.parts === 1 || !lastOk || read.ids.length >= read.parts) return
    const t = setTimeout(() => sendPart(read.ids.length), GAP_MS)
    return () => clearTimeout(t)
    // sendPart is new each render; the part to send follows from the ids alone.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [lastOk, read.ids.length, read.parts])
  const name = `AT24C32 ${addrHex(addr)}`

  const doRead = () => {
    const a = parseAt(at)
    if (a === undefined) return setProblem(`Memory address must be hex from 0000 to ${(SIZE - 1).toString(16).toUpperCase()}.`)
    const n = Math.min(count, SIZE - a)
    setProblem('')
    send.mutate({ name: 'i2c.xfer', args: readOps(addr, a, n) }, { onSuccess: (c) => setRead({ ids: [c.id], at: a, parts: 1 }) })
  }
  const doReadAll = () => {
    setProblem('')
    setRead({ ids: [], at: 0, parts: PARTS })
    sendPart(0)
  }
  const doWrite = (e: FormEvent) => {
    e.preventDefault()
    const a = parseAt(at)
    if (a === undefined) return setProblem(`Memory address must be hex from 0000 to ${(SIZE - 1).toString(16).toUpperCase()}.`)
    const bytes = mode === 'text' ? textHex(data) : parseHex(data)
    if (bytes === undefined) return setProblem('Data must be pairs of hex digits.')
    const args = writeOps(addr, a, bytes)
    if (typeof args === 'string') return setProblem(args)
    setProblem('')
    send.mutate({ name: 'i2c.xfer', args }, { onSuccess: (c) => setWrote(c.id) })
  }

  return (
    <Card role="region" aria-label={name}>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <MemoryStick aria-hidden className="size-4 text-muted-foreground" />
          {name}
        </CardTitle>
        <CardDescription>4 KB EEPROM: keeps its bytes without power.</CardDescription>
        {canWrite && (
          <CardAction>
            <Button size="sm" variant="destructive-outline" disabled={detach.isPending} onClick={() => detach.mutate(addr)}>
              Detach
            </Button>
          </CardAction>
        )}
      </CardHeader>
      <CardPanel className="space-y-3 text-sm">
        {canWrite && (
          <form onSubmit={doWrite} className="grid gap-3">
            <div className="flex flex-wrap items-end gap-3">
              <div className="grid w-24 gap-1">
                <Label htmlFor={`ee-at-${addr}`}>Address</Label>
                <Input id={`ee-at-${addr}`} className="font-mono" value={at} onChange={(e) => setAt(e.target.value)} />
              </div>
              <div className="grid w-24 gap-1">
                <Label htmlFor={`ee-n-${addr}`}>Bytes</Label>
                <Input
                  id={`ee-n-${addr}`}
                  type="number"
                  min={1}
                  max={MAX_READ}
                  value={count}
                  onChange={(e) => setCount(Math.min(MAX_READ, Math.max(1, Math.trunc(Number(e.target.value) || 1))))}
                />
              </div>
              <Button type="button" size="sm" disabled={busy} onClick={doRead}>
                Read
              </Button>
              <Button type="button" size="sm" variant="outline" disabled={busy} onClick={doReadAll}>
                Read all 4 KB
              </Button>
            </div>
            <div className="flex flex-wrap items-end gap-3 border-t pt-3">
              <NativeSelect aria-label="Data as" value={mode} onChange={(e) => setMode(e.target.value as 'text' | 'hex')}>
                <option value="text">Text</option>
                <option value="hex">Hex</option>
              </NativeSelect>
              <div className="grid min-w-40 flex-1 gap-1">
                <Label htmlFor={`ee-data-${addr}`}>Data to write at the address</Label>
                <Input id={`ee-data-${addr}`} className="font-mono" placeholder={mode === 'text' ? 'hello' : '48 49'} value={data} onChange={(e) => setData(e.target.value)} />
              </div>
              <Button type="submit" size="sm" variant="outline" disabled={busy}>
                Write
              </Button>
              {writeOut?.status === 'ok' && <Badge variant="success">Written</Badge>}
            </div>
            <p className="text-muted-foreground text-xs">One write stays within a 32-byte page (0000–001F, 0020–003F, …).</p>
          </form>
        )}
        {canWrite && !on && <p className="text-muted-foreground">Enable the bus to use the EEPROM.</p>}
        {read.parts > 1 && ok < read.parts && (
          <div className="grid gap-1">
            <span className="text-muted-foreground text-xs">{`Read ${ok} of ${read.parts} parts (${ok * 512} of ${SIZE} bytes)`}</span>
            <div
              role="progressbar"
              aria-label="Reading the EEPROM"
              aria-valuemin={0}
              aria-valuemax={read.parts}
              aria-valuenow={ok}
              className="h-1.5 overflow-hidden rounded-full bg-muted"
            >
              <div className={failed ? 'h-full bg-destructive transition-all' : 'h-full bg-violet-500 transition-all'} style={{ width: `${(ok / read.parts) * 100}%` }} />
            </div>
          </div>
        )}
        {r && (
          <pre aria-label="Memory" className="max-h-72 overflow-auto rounded-lg border bg-muted/40 px-3 py-2 font-mono text-xs">
            {dump(read.at, r).join('\n')}
          </pre>
        )}
        {[problem, outs.map(failure).find(Boolean), failure(writeOut), (send.error ?? detach.error)?.message].filter(Boolean).map((m) => (
          <Alert key={m} variant="error" role="status">
            <AlertDescription>{m}</AlertDescription>
          </Alert>
        ))}
      </CardPanel>
    </Card>
  )
}
