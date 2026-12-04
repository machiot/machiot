import { useSuspenseQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { boardOf, type BoardI2c } from '@/api/boards'
import { deviceQuery } from '@/api/devices'
import { busQuery, i2cDevicesQuery, useDeleteBus, usePutBus, type Bus } from '@/api/i2c'
import { hasRole, useOrgId, useSession } from '@/app/session'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardAction, CardDescription, CardHeader, CardPanel, CardTitle } from '@/components/ui/card'
import { Empty, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from '@/components/ui/empty'
import { Label } from '@/components/ui/label'
import { Cable, Cpu } from 'lucide-react'
import { NativeSelect } from '@/components/ui/native-select'
import { ScanCard } from './ScanCard'
import { ConsoleCard } from './ConsoleCard'
import { AdcCard } from './AdcCard'
import { EepromCard } from './EepromCard'
import { RtcCard } from './RtcCard'
import { DisplayCard } from './DisplayCard'

export function I2cPage({ id }: { id: string }) {
  const orgId = useOrgId()
  const canWrite = hasRole(useSession(), 'operator')
  const { data: device } = useSuspenseQuery(deviceQuery(orgId, id))
  const { data: bus } = useSuspenseQuery(busQuery(orgId, id))
  const { data: attached } = useSuspenseQuery(i2cDevicesQuery(orgId, id))
  const i2c = boardOf(device.board)?.i2c
  if (!i2c) return <p className="text-muted-foreground text-sm">This board has no I2C bus.</p>
  const on = !!bus.desired
  // Set up the bus, find and try chips, then use the attached ones.
  return (
    <div className="space-y-6">
      <BusCard deviceId={id} i2c={i2c} bus={bus} canWrite={canWrite} />
      <div className="grid grid-cols-1 items-start gap-4 lg:grid-cols-2">
        <ScanCard deviceId={id} on={on} attached={attached.map((d) => d.addr)} canWrite={canWrite} />
        <ConsoleCard deviceId={id} on={on} canWrite={canWrite} />
      </div>
      <section aria-labelledby="attached" className="space-y-3">
        <div className="flex flex-wrap items-baseline gap-x-3">
          <h2 id="attached" className="font-heading font-medium text-lg">
            Attached chips
          </h2>
          <span className="text-muted-foreground text-sm">{attached.length || 'none yet'}</span>
        </div>
        {attached.length === 0 ? (
          <Empty className="rounded-2xl border border-dashed">
            <EmptyHeader>
              <EmptyMedia variant="icon">
                <Cpu />
              </EmptyMedia>
              <EmptyTitle>No chips attached</EmptyTitle>
              <EmptyDescription>Scan the bus, then attach a chip it finds</EmptyDescription>
            </EmptyHeader>
          </Empty>
        ) : (
          <div className="grid grid-cols-1 items-start gap-4 lg:grid-cols-2">
            {attached.map((d) => {
              const props = { deviceId: id, addr: d.addr, on, canWrite }
              switch (d.driver) {
                case 'ads1115':
                  return <AdcCard key={d.addr} {...props} streamMs={d.stream_ms} range={d.range} />
                case 'ds3231':
                  return <RtcCard key={d.addr} {...props} />
                case 'at24c32':
                  return <EepromCard key={d.addr} {...props} />
                default:
                  return <DisplayCard key={d.addr} {...props} driver={d.driver} />
              }
            })}
          </div>
        )}
      </section>
    </div>
  )
}

const pair = (p: { sda: number; scl: number }) => `SDA ${p.sda} / SCL ${p.scl}`
const khz = (hz: number) => `${hz / 1000} kHz`

/** BusCard turns the bus on with one of the profile's pin pairs and speeds, or off. */
export function BusCard({ deviceId, i2c, bus, canWrite }: { deviceId: string; i2c: BoardI2c; bus: Bus; canWrite: boolean }) {
  const put = usePutBus(deviceId)
  const del = useDeleteBus(deviceId)
  const [pin, setPin] = useState(0)
  const [hz, setHz] = useState(i2c.hz[0])
  const on = bus.desired
  const err = bus.reported?.err
  const failed = put.error ?? del.error
  return (
    <Card role="region" aria-label="Bus">
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <Cable aria-hidden className="size-4 text-muted-foreground" />
          Bus
        </CardTitle>
        <CardDescription>The pins and speed the device drives the I2C bus on</CardDescription>
        <CardAction className="flex gap-1">
          {bus.pending && <Badge variant="warning">pending</Badge>}
          <Badge variant={on ? 'success' : 'secondary'}>{on ? 'On' : 'Off'}</Badge>
        </CardAction>
      </CardHeader>
      <CardPanel className="space-y-3 text-sm">
        {on ? (
          <>
            <p className="font-medium font-mono text-base">{`${pair(on)} · ${khz(on.hz)}`}</p>
            {err && (
              <Alert variant="error">
                <AlertDescription>The device refused the bus: {err}</AlertDescription>
              </Alert>
            )}
            {canWrite && (
              <Button size="sm" variant="outline" disabled={del.isPending} onClick={() => (put.reset(), del.mutate())}>
                Disable
              </Button>
            )}
          </>
        ) : (
          <>
            {!canWrite && <p className="text-muted-foreground">The bus is off.</p>}
            {canWrite && (
              <div className="flex flex-wrap items-end gap-4">
                <div className="grid gap-1">
                  <Label htmlFor="i2c-pins">Pins</Label>
                  <NativeSelect id="i2c-pins" aria-label="Pins" value={pin} onChange={(e) => setPin(Number(e.target.value))}>
                    {i2c.pins.map((p, i) => (
                      <option key={pair(p)} value={i}>
                        {pair(p)}
                      </option>
                    ))}
                  </NativeSelect>
                </div>
                <div className="grid gap-1">
                  <span className="font-medium text-sm">Speed</span>
                  <div role="group" aria-label="Speed" className="flex gap-1">
                    {i2c.hz.map((h) => (
                      <Button key={h} size="sm" variant={h === hz ? 'default' : 'outline'} aria-pressed={h === hz} onClick={() => setHz(h)}>
                        {khz(h)}
                      </Button>
                    ))}
                  </div>
                </div>
                <Button disabled={put.isPending} onClick={() => (del.reset(), put.mutate({ ...i2c.pins[pin], hz }))}>
                  Enable
                </Button>
              </div>
            )}
          </>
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
