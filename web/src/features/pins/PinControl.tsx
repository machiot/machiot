import { useQuery } from '@tanstack/react-query'
import { useEffect, useState } from 'react'
import { commandQuery, useSendCommand, type SendBody } from '@/api/commands'
import { useOrgId } from '@/app/session'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { NativeSelect } from '@/components/ui/native-select'
import { Slider } from '@/components/ui/slider'
import type { Row } from './PinsPage'

/** PinControl sends pin commands for one pin and shows how the last one ended. */
export function PinControl({ deviceId, row }: { deviceId: string; row: Row }) {
  const orgId = useOrgId()
  const send = useSendCommand(deviceId)
  const [cmdId, setCmdId] = useState('')
  const { data: cmd } = useQuery({ ...commandQuery(orgId, deviceId, cmdId), enabled: cmdId !== '' })
  const s = row.state
  const mode = s?.mode || s?.reported_mode || ''
  const level = s?.value ?? s?.reported_value ?? 0
  const [duty, setDuty] = useState(s?.value ?? 0)
  // The server's value wins when the pins change (a rollback, or another client's write).
  useEffect(() => setDuty(s?.value ?? 0), [s?.value])

  const run = (name: SendBody['name'], args: Record<string, unknown>) =>
    send.mutate({ name, args: { p: row.p, ...args } }, { onSuccess: (c) => setCmdId(c.id) })
  // Send only a real change: releasing the thumb where it started commits the same value.
  const commitDuty = (v: number) => v !== s?.value && run('pwm.set', { duty: v })

  return (
    <div className="mt-3 space-y-2 border-t pt-3">
      <div className="flex flex-wrap items-center gap-2">
        <NativeSelect aria-label="Mode" value={mode} onChange={(e) => run('pin.mode', { m: e.target.value })}>
          {!mode && <option value="">Set mode…</option>}
          {row.modes?.map((m) => (
            <option key={m} value={m}>
              {m}
            </option>
          ))}
        </NativeSelect>
        {mode === 'output' && (
          <Button size="sm" variant="outline" onClick={() => run('pin.write', { v: level ? 0 : 1 })}>
            {level ? 'Turn off' : 'Turn on'}
          </Button>
        )}
        {(mode.startsWith('input') || mode === 'adc') && (
          <Button size="sm" variant="outline" onClick={() => run('pin.read', {})}>
            Read
          </Button>
        )}
        {mode === 'pwm' && (
          <Slider
            thumbLabel="Duty"
            min={0}
            max={1000}
            step={10}
            value={duty}
            className="w-32"
            onValueChange={(v) => setDuty(v as number)}
            onValueCommitted={(v) => commitDuty(v as number)}
          />
        )}
      </div>
      {cmd && cmd.status !== 'pending' && cmd.status !== 'ok' && (
        <Alert variant="error" role="status">
          <AlertDescription>
            {cmd.status === 'expired' ? 'expired: applies when the device reconnects' : `${cmd.status}: ${cmd.reason || 'no reason given'}`}
          </AlertDescription>
        </Alert>
      )}
      {send.isError && (
        <Alert variant="error">
          <AlertDescription>{send.error.message}</AlertDescription>
        </Alert>
      )}
    </div>
  )
}
