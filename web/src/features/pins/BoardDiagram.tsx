import { useState } from 'react'
import type { Board } from '@/api/boards'
import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import type { HeaderPin, Layout } from './layouts'
import { show, type Row } from './PinsPage'

export type Kind = 'power' | 'reserved' | 'unset' | 'high' | 'low' | 'input' | 'pwm' | 'adc'

/** kind picks a header pin's colour from what the device reported (or was last asked for). */
export function kind(h: HeaderPin, row: Row | undefined): Kind {
  if (h.p === undefined) return 'power'
  if (!row || row.reserved) return 'reserved'
  const s = row.state
  const mode = s?.reported_mode || s?.mode || ''
  if (!mode) return 'unset'
  if (mode === 'output') return (s?.reported_value ?? s?.value) ? 'high' : 'low'
  if (mode.startsWith('input')) return 'input'
  return mode === 'pwm' ? 'pwm' : 'adc'
}

export const fill: Record<Kind, string> = {
  power: 'fill-muted-foreground/50 stroke-none',
  reserved: 'fill-muted stroke-muted-foreground/40',
  unset: 'fill-background stroke-muted-foreground',
  high: 'fill-success stroke-success',
  low: 'fill-background stroke-success',
  input: 'fill-info stroke-info',
  pwm: 'fill-warning stroke-warning',
  adc: 'fill-violet-500 stroke-violet-500',
}
const legend: [Kind, string][] = [
  ['high', 'output high'], ['low', 'output low'], ['input', 'input'], ['pwm', 'PWM'], ['adc', 'ADC'],
  ['unset', 'not configured'], ['reserved', 'reserved'], ['power', 'power / ground'],
]

const W = 240
const PITCH = 22
const TOP = 84 // room for the module above the first pin

function remembered(deviceId: string, ids: string[]): string {
  try {
    const v = localStorage.getItem(`machiotd.layout.${deviceId}`)
    if (v && ids.includes(v)) return v
  } catch { /* storage blocked: use the default */ }
  return ids[0]
}

/** BoardDiagram draws the board's headers coloured by pin state; a click on a GPIO selects its card. */
export function BoardDiagram({ variants, rows, board, deviceId, selected, onSelect }: {
  variants: Layout[]; rows: Row[]; board: Board | undefined; deviceId: string; selected?: number; onSelect: (p: number) => void
}) {
  const [id, setId] = useState(() => remembered(deviceId, variants.map((v) => v.id)))
  const layout = variants.find((v) => v.id === id) ?? variants[0]
  const byPin = new Map(rows.map((r) => [r.p, r]))
  const n = Math.max(layout.left.length, layout.right.length)
  const H = TOP + n * PITCH + 30

  const choose = (v: string) => {
    setId(v)
    try { localStorage.setItem(`machiotd.layout.${deviceId}`, v) } catch { /* per-viewer convenience only */ }
  }

  const pin = (h: HeaderPin, i: number, side: 'left' | 'right') => {
    const row = h.p === undefined ? undefined : byPin.get(h.p)
    const k = kind(h, row)
    const x = side === 'left' ? 18 : W - 18
    const y = TOP + i * PITCH
    const usable = k !== 'power' && k !== 'reserved'
    const s = row?.state
    const status = k === 'power' ? '' : row?.reserved ?? (s ? `${s.reported_mode || s.mode}: ${show(s.reported_mode || s.mode, s.reported_value, board)}` : 'not configured')
    const label = [h.name, row?.label, status].filter(Boolean).join(' · ')
    const go = () => usable && h.p !== undefined && onSelect(h.p)
    return (
      <g
        key={`${side}${i}`}
        role={usable ? 'button' : 'img'}
        tabIndex={usable ? 0 : undefined}
        aria-label={label}
        aria-pressed={usable ? selected === h.p : undefined}
        className={cn(usable && 'cursor-pointer outline-none [&:focus-visible>circle:first-of-type]:stroke-ring')}
        onClick={go}
        onKeyDown={(e) => (e.key === 'Enter' || e.key === ' ') && (e.preventDefault(), go())}
      >
        <title>{label}</title>
        {usable && selected === h.p && <circle cx={x} cy={y} r={10} className="fill-none stroke-foreground" strokeWidth={2} />}
        {k === 'power' ? (
          <rect x={x - 6} y={y - 6} width={12} height={12} rx={2} className={fill[k]} />
        ) : (
          <circle cx={x} cy={y} r={6.5} strokeWidth={2} className={fill[k]} />
        )}
        {s?.pending && <circle cx={x} cy={y} r={10} className="fill-none stroke-warning" strokeWidth={1.5} strokeDasharray="3 2" />}
        <text
          x={side === 'left' ? x + 16 : x - 16}
          y={y + 4}
          textAnchor={side === 'left' ? 'start' : 'end'}
          className={cn('font-mono text-[11px]', k === 'reserved' || k === 'power' ? 'fill-muted-foreground' : 'fill-foreground')}
        >
          {h.name}
        </text>
      </g>
    )
  }

  return (
    <figure className="flex flex-col items-center gap-3 rounded-2xl border bg-card p-4 shadow-xs/5">
      {variants.length > 1 && (
        <div role="group" aria-label="Board variant" className="flex gap-1">
          {variants.map((v) => (
            <Button key={v.id} size="sm" variant={v.id === layout.id ? 'default' : 'outline'} aria-pressed={v.id === layout.id} onClick={() => choose(v.id)}>
              {v.name}
            </Button>
          ))}
        </div>
      )}
      <svg viewBox={`0 0 ${W} ${H}`} className="w-full max-w-xs" role="group" aria-label={`${board?.name ?? 'Board'}, ${layout.name}`}>
        <rect x={4} y={4} width={W - 8} height={H - 16} rx={10} className="fill-muted/60 stroke-border" />
        <rect x={62} y={14} width={W - 124} height={52} rx={4} className="fill-muted-foreground/20 stroke-muted-foreground/40" />
        <path d={`M76 26 h12 v14 h12 v-14 h12 v14 h12 v-14 h12 v14`} className="fill-none stroke-muted-foreground/40" strokeWidth={2} />
        <rect x={W / 2 - 20} y={H - 30} width={40} height={24} rx={3} className="fill-muted-foreground/30 stroke-muted-foreground/50" />
        {layout.left.map((h, i) => pin(h, i, 'left'))}
        {layout.right.map((h, i) => pin(h, i, 'right'))}
      </svg>
      <figcaption>
        <ul className="flex flex-wrap justify-center gap-x-3 gap-y-1 text-xs text-muted-foreground">
          {legend.map(([k, text]) => (
            <li key={k} className="flex items-center gap-1">
              <svg viewBox="0 0 12 12" className="size-3" aria-hidden>
                <circle cx={6} cy={6} r={4.5} strokeWidth={1.5} className={fill[k]} />
              </svg>
              {text}
            </li>
          ))}
        </ul>
      </figcaption>
    </figure>
  )
}
