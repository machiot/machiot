import { useSuspenseQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { boardOf, type Board } from '@/api/boards'
import { capsOf, deviceQuery } from '@/api/devices'
import { pinsQuery, type Pin } from '@/api/pins'
import { hasRole, useOrgId, useSession } from '@/app/session'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Card } from '@/components/ui/card'
import { cn } from '@/lib/utils'
import { BoardDiagram, fill, kind, type Kind } from './BoardDiagram'
import { layouts } from './layouts'
import { PinControl } from './PinControl'

export type Row = { p: number; label: string; reserved?: string; modes?: string[]; state?: Pin }

/**
 * pinRows joins the board profile with the pin state; state for a pin the profile lacks still shows.
 * A pin the server reserves (SDA and SCL while the I2C bus is on) is reserved with its reason.
 */
export function pinRows(board: Board | undefined, pins: Pin[]): Row[] {
  const byPin = new Map(pins.map((s) => [s.pin, s]))
  const rows: Row[] = (board?.pins ?? []).map((bp) => {
    const s = byPin.get(bp.p)
    return { ...bp, reserved: s?.reserved || bp.reserved, state: s }
  })
  for (const s of pins)
    if (!rows.some((r) => r.p === s.pin)) rows.push({ p: s.pin, label: `Pin ${s.pin}`, reserved: s.reserved || undefined, state: s })
  return rows.sort((a, b) => a.p - b.p)
}

export function show(mode: string, v: number | null, board: Board | undefined): string {
  if (v === null) return '—'
  if (mode === 'adc') return board ? `${v} / ${board.adc.max} (${Math.round((v / board.adc.max) * 100)}%)` : String(v)
  if (mode === 'output' || mode.startsWith('input')) return v ? 'high' : 'low'
  return String(v) // pwm duty
}

export function PinsPage({ id }: { id: string }) {
  const orgId = useOrgId()
  const operator = hasRole(useSession(), 'operator')
  const { data: device } = useSuspenseQuery(deviceQuery(orgId, id))
  const { data: pins } = useSuspenseQuery(pinsQuery(orgId, id))
  // An image without the pins feature (a loop build, or one that left pins out) reports no gpio cap,
  // and the server refuses its pin commands with 409 feature_absent: the tab shows the pins read-only.
  const byLoop = !capsOf(device).includes('gpio')
  const canWrite = operator && !byLoop
  const board = boardOf(device.board)
  const rows = pinRows(board, pins)
  const variants = layouts[device.board]
  const [selected, setSelected] = useState<number>()
  const select = (p: number) => {
    setSelected(p)
    document.getElementById(`pin-${p}`)?.scrollIntoView?.({ behavior: 'smooth', block: 'center' })
  }
  // Reserved pins rarely change, so they get their own compact section; the rest stay in pin order.
  const usable = rows.filter((r) => !r.reserved)
  const reserved = rows.filter((r) => r.reserved)
  const inUse = usable.filter((r) => r.state?.reported_mode || r.state?.mode).length
  return (
    <>
      {byLoop && (
        <Alert variant="info" className="mb-6">
          <AlertDescription>This firmware has no pin commands: its loop drives the pins, or its build left Pins out.</AlertDescription>
        </Alert>
      )}
      <div className={cn('grid items-start gap-6', variants && 'lg:grid-cols-[20rem_1fr]')}>
        {variants && (
          <div className="lg:sticky lg:top-4">
            <BoardDiagram variants={variants} rows={rows} board={board} deviceId={id} selected={selected} onSelect={select} />
          </div>
        )}
        <div className="min-w-0 space-y-6">
          <section aria-labelledby="gpio" className="space-y-3">
            <Heading id="gpio" title="GPIO" note={`${inUse} of ${usable.length} in use`} />
            <ul className="grid gap-3 sm:grid-cols-2 2xl:grid-cols-3">
              {usable.map((r) => (
                <PinCard key={r.p} row={r} board={board} deviceId={id} canWrite={canWrite} selected={r.p === selected} />
              ))}
            </ul>
          </section>
          {reserved.length > 0 && (
            <section aria-labelledby="reserved" className="space-y-3">
              <Heading id="reserved" title="Reserved" note="Used by the board or a bus; not controllable here" />
              <ul className="grid gap-2 sm:grid-cols-2 2xl:grid-cols-3">
                {reserved.map((r) => (
                  <li
                    key={r.p}
                    id={`pin-${r.p}`}
                    aria-label={r.label}
                    aria-disabled
                    className="flex items-center gap-2 rounded-xl border border-dashed bg-muted/40 px-3 py-2 text-sm"
                  >
                    <Dot k="reserved" />
                    <span className="font-medium text-muted-foreground">{r.label}</span>
                    <span className="ml-auto truncate text-muted-foreground text-xs" title={r.reserved}>
                      {r.reserved}
                    </span>
                  </li>
                ))}
              </ul>
            </section>
          )}
        </div>
      </div>
    </>
  )
}

function Heading({ id, title, note }: { id: string; title: string; note: string }) {
  return (
    <div className="flex flex-wrap items-baseline gap-x-3">
      <h2 id={id} className="font-heading font-medium text-lg">
        {title}
      </h2>
      <span className="text-muted-foreground text-sm">{note}</span>
    </div>
  )
}

/** Dot is a pin's colour from the board diagram's legend. */
function Dot({ k }: { k: Kind }) {
  return (
    <svg viewBox="0 0 12 12" className="size-3 shrink-0" aria-hidden>
      <circle cx={6} cy={6} r={4.5} strokeWidth={1.5} className={fill[k]} />
    </svg>
  )
}

function PinCard({ row, board, deviceId, canWrite, selected }: { row: Row; board: Board | undefined; deviceId: string; canWrite: boolean; selected: boolean }) {
  const s = row.state
  const mode = s?.reported_mode || s?.mode || ''
  const modeText = s && s.mode && s.mode !== s.reported_mode ? `${s.reported_mode || '—'} → ${s.mode}` : mode
  const valueText =
    s && s.pending && s.value !== null && s.value !== s.reported_value
      ? `${show(mode, s.reported_value, board)} → ${show(s.mode || mode, s.value, board)}`
      : show(mode, s?.reported_value ?? null, board)
  // A bar for the analog modes: ADC against the board's range, PWM duty out of 1000.
  const v = s?.reported_value
  const max = mode === 'adc' ? board?.adc.max : mode === 'pwm' ? 1000 : undefined
  const level = v != null && max ? Math.min(100, Math.round((v / max) * 100)) : undefined
  return (
    <li id={`pin-${row.p}`} aria-label={row.label} aria-current={selected || undefined} className="scroll-mt-4">
      <Card className={cn('h-full gap-0 p-4 text-sm transition-shadow', selected && 'ring-2 ring-ring', !mode && 'bg-muted/20')}>
        <div className="flex items-center gap-2">
          <Dot k={kind({ name: row.label, p: row.p }, row)} />
          <span className="font-medium">{row.label}</span>
          <span className="ml-auto flex items-center gap-1">
            {s?.pending && <Badge variant="warning">pending</Badge>}
            {modeText && (
              <Badge variant="outline" className="font-mono">
                {modeText}
              </Badge>
            )}
          </span>
        </div>
        {!s || !mode ? (
          <p className="mt-2 text-muted-foreground">not configured</p>
        ) : (
          <>
            <p className="mt-2 font-medium font-mono text-xl tabular-nums" aria-label="Value">
              {valueText}
            </p>
            {level !== undefined && (
              <div className="mt-2 h-1.5 overflow-hidden rounded-full bg-muted" aria-hidden>
                <div className={cn('h-full rounded-full', mode === 'adc' ? 'bg-violet-500' : 'bg-warning')} style={{ width: `${level}%` }} />
              </div>
            )}
          </>
        )}
        {canWrite && row.modes && <PinControl deviceId={deviceId} row={row} />}
      </Card>
    </li>
  )
}
