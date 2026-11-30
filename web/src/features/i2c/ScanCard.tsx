import { useState } from 'react'
import { useCommandResult, useSendCommand } from '@/api/commands'
import { useAttach } from '@/api/i2c'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Badge } from '@/components/ui/badge'
import { Card, CardAction, CardDescription, CardHeader, CardPanel, CardTitle } from '@/components/ui/card'
import { Radar } from 'lucide-react'
import { addrHex, chipsAt, driverAt, driverNames } from './chips'

/** ScanCard sends i2c.scan and lists the addresses that answered. */
export function ScanCard({ deviceId, on, attached, canWrite }: { deviceId: string; on: boolean; attached: number[]; canWrite: boolean }) {
  const send = useSendCommand(deviceId)
  const attach = useAttach(deviceId)
  const [cmdId, setCmdId] = useState('')
  const out = useCommandResult(deviceId, cmdId)
  const found = out?.status === 'ok' ? (out.result as { found?: number[] } | undefined)?.found : undefined
  const failed = send.error ?? attach.error
  return (
    <Card role="region" aria-label="Scan">
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <Radar aria-hidden className="size-4 text-muted-foreground" />
          Scan
        </CardTitle>
        <CardDescription>Find the chips that answer on the bus.</CardDescription>
        {canWrite && (
          <CardAction>
            <Button
              size="sm"
              disabled={!on || send.isPending || out?.status === 'pending'}
              onClick={() => send.mutate({ name: 'i2c.scan' }, { onSuccess: (c) => setCmdId(c.id) })}
            >
              Scan
            </Button>
          </CardAction>
        )}
      </CardHeader>
      <CardPanel className="space-y-3 text-sm">
        {!on && <p className="text-muted-foreground">Enable the bus to scan.</p>}
        {out?.status === 'pending' && <p className="text-muted-foreground">Scanning…</p>}
        {found?.length === 0 && <p>No device answered: check wiring, power and pull-ups.</p>}
        {found && found.length > 0 && (
          <ul className="divide-y rounded-lg border">
            {found.map((a) => (
              <li key={a} aria-label={addrHex(a)} className="flex items-center gap-3 px-3 py-2">
                <Badge variant="outline" className="font-mono">
                  {addrHex(a)}
                </Badge>
                <span className="text-muted-foreground">{chipsAt(a).join(', ') || 'unknown chip'}</span>
                {canWrite && driverAt(a) && !attached.includes(a) && (
                  <Button size="sm" variant="outline" className="ml-auto" disabled={attach.isPending} onClick={() => attach.mutate({ addr: a, driver: driverAt(a)! })}>
                    {`Attach as ${driverNames[driverAt(a)!]}`}
                  </Button>
                )}
              </li>
            ))}
          </ul>
        )}
        {out && out.status !== 'pending' && out.status !== 'ok' && (
          <Alert variant="error" role="status">
            <AlertDescription>{`${out.status}: ${out.reason || 'no reason given'}`}</AlertDescription>
          </Alert>
        )}
        {failed && (
          <Alert variant="error">
            <AlertDescription>{failed.message}</AlertDescription>
          </Alert>
        )}
      </CardPanel>
    </Card>
  )
}
