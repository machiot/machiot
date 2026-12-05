import type { Series } from '@/api/telemetry'
import { metric } from '@/lib/format'

const W = 300
const H = 80
const r = (x: number) => Math.round(x * 10) / 10
// The second line is dashed as well as lighter, so colour is never the only difference.
const strokes = [
  { stroke: 'var(--foreground)' },
  { stroke: 'var(--muted-foreground)', strokeDasharray: '4 3' },
  // Series 3-8: Okabe-Ito colours (colour-blind-safe, readable on light and dark), dashes vary too.
  { stroke: '#0072B2' },
  { stroke: '#D55E00', strokeDasharray: '4 3' },
  { stroke: '#009E73' },
  { stroke: '#CC79A7', strokeDasharray: '4 3' },
  { stroke: '#E69F00' },
  { stroke: '#56B4E9', strokeDasharray: '4 3' },
]

/** polyline maps (time, value) points into the chart box; y grows downwards. */
export function polyline(pts: { t: number; v: number }[], from: number, to: number, lo: number, hi: number): string {
  return pts.map((p) => `${r(((p.t - from) / (to - from)) * W)},${r(H - ((p.v - lo) / (hi - lo)) * H)}`).join(' ')
}

export const fmt = (v: number | undefined) => (v === undefined ? '—' : Number.isInteger(v) ? String(v) : v.toFixed(1))
const show = (f: (v: number) => string, v: number | undefined) => (v === undefined ? '—' : f(v))

/** LineChart draws up to eight series over [from, to) in ms, with their latest values as text in each key's unit.
 * name, when set, is the legend label (key still picks the unit and format). */
export function LineChart({ label, series, from, to }: { label: string; series: (Series & { name?: string })[]; from: number; to: number }) {
  const lines = series.map((s) => ({ key: s.key, name: s.name ?? metric(s.key).label, pts: s.points.map((p) => ({ t: Date.parse(p.ts), v: p.v })) }))
  const vs = lines.flatMap((l) => l.pts.map((p) => p.v))
  const min = Math.min(...vs)
  const max = Math.max(...vs)
  const [lo, hi] = min === max ? [min - 1, max + 1] : [min, max]
  const axis = metric(series[0]?.key ?? '').format
  return (
    <figure aria-label={label} className="p-4 text-sm">
      <figcaption className="mb-2 flex flex-wrap gap-x-4">
        <span className="font-medium">{label}</span>
        {lines.map((l, i) => (
          <span key={i} className="text-muted-foreground">
            {lines.length > 2 && (
              <span aria-hidden className="mr-1 inline-block h-0.5 w-3 align-middle" style={{ background: strokes[i % strokes.length].stroke }} />
            )}
            {`${l.name}: ${show(metric(l.key).format, l.pts.at(-1)?.v)}`}
          </span>
        ))}
      </figcaption>
      {vs.length === 0 ? (
        <p className="text-muted-foreground">No data in this range.</p>
      ) : (
        <div className="flex gap-2">
          <div className="flex flex-col justify-between text-xs text-muted-foreground" aria-hidden>
            <span>{axis(hi)}</span>
            <span>{axis(lo)}</span>
          </div>
          <svg viewBox={`0 0 ${W} ${H}`} preserveAspectRatio="none" className="h-24 w-full" aria-hidden>
            {lines.map((l, i) => (
              <polyline
                key={i}
                points={polyline(l.pts, from, to, lo, hi)}
                fill="none"
                strokeWidth={1.5}
                vectorEffect="non-scaling-stroke"
                {...strokes[i % strokes.length]}
              />
            ))}
          </svg>
        </div>
      )}
    </figure>
  )
}
