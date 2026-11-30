import type { Series } from '@/api/telemetry'
import { metric } from '@/lib/format'

const W = 300
const H = 80
const r = (x: number) => Math.round(x * 10) / 10
// The second line is dashed as well as lighter, so colour is never the only difference.
const strokes = [
  { stroke: 'var(--foreground)' },
  { stroke: 'var(--muted-foreground)', strokeDasharray: '4 3' },
]

/** polyline maps (time, value) points into the chart box; y grows downwards. */
export function polyline(pts: { t: number; v: number }[], from: number, to: number, lo: number, hi: number): string {
  return pts.map((p) => `${r(((p.t - from) / (to - from)) * W)},${r(H - ((p.v - lo) / (hi - lo)) * H)}`).join(' ')
}

export const fmt = (v: number | undefined) => (v === undefined ? '—' : Number.isInteger(v) ? String(v) : v.toFixed(1))
const show = (f: (v: number) => string, v: number | undefined) => (v === undefined ? '—' : f(v))

/** LineChart draws up to two series over [from, to) in ms, with their latest values as text in each key's unit. */
export function LineChart({ label, series, from, to }: { label: string; series: Series[]; from: number; to: number }) {
  const lines = series.map((s) => ({ key: s.key, pts: s.points.map((p) => ({ t: Date.parse(p.ts), v: p.v })) }))
  const vs = lines.flatMap((l) => l.pts.map((p) => p.v))
  const min = Math.min(...vs)
  const max = Math.max(...vs)
  const [lo, hi] = min === max ? [min - 1, max + 1] : [min, max]
  const axis = metric(series[0]?.key ?? '').format
  return (
    <figure aria-label={label} className="p-4 text-sm">
      <figcaption className="mb-2 flex flex-wrap gap-x-4">
        <span className="font-medium">{label}</span>
        {lines.map((l) => (
          <span key={l.key} className="text-muted-foreground">
            {`${metric(l.key).label}: ${show(metric(l.key).format, l.pts.at(-1)?.v)}`}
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
                key={l.key}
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
