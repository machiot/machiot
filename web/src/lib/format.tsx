// Readable dates, durations, sizes and telemetry names for the whole dashboard.
// Everything uses the browser's locale and time zone.

const at = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'short' })
const onDay = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium' })
const clock = new Intl.DateTimeFormat(undefined, { timeStyle: 'short' })
const rel = new Intl.RelativeTimeFormat(undefined, { numeric: 'auto' })

/** dateTime is "22 Nov 2026, 7:23 pm". */
export const dateTime = (iso: string | number | Date) => at.format(new Date(iso))
/** date is "22 Nov 2026". */
export const date = (iso: string | number | Date) => onDay.format(new Date(iso))
/** time is "7:23 pm". */
export const time = (iso: string | number | Date) => clock.format(new Date(iso))

const steps: [Intl.RelativeTimeFormatUnit, number][] = [
  ['second', 60],
  ['minute', 60],
  ['hour', 24],
  ['day', 7],
]

/** ago is "just now", "5 minutes ago", "yesterday" or "in 3 days"; past a week it is the date. */
export function ago(iso: string | number | Date, now = Date.now()): string {
  let v = (new Date(iso).getTime() - now) / 1000
  if (Math.abs(v) < 45) return 'just now'
  for (const [unit, size] of steps) {
    if (Math.abs(v) < size) return rel.format(Math.round(v), unit)
    v /= size
  }
  return date(iso)
}

/** When shows a moment as "5 minutes ago", with the exact time on hover. */
export function When({ at: iso }: { at: string }) {
  return (
    <time dateTime={iso} title={dateTime(iso)}>
      {ago(iso)}
    </time>
  )
}

/** duration takes milliseconds: "850 µs", "450 ms", "30 s", "5 min", "2 h 5 min", "3 d 4 h". */
export function duration(ms: number): string {
  if (ms < 1) return `${Math.round(ms * 1000)} µs`
  if (ms < 1000) return `${Math.round(ms)} ms`
  const s = Math.round(ms / 1000)
  if (s < 60) return `${s} s`
  const m = Math.floor(s / 60)
  if (m < 60) return `${m} min`
  const h = Math.floor(m / 60)
  if (h < 24) return m % 60 ? `${h} h ${m % 60} min` : `${h} h`
  return h % 24 ? `${Math.floor(h / 24)} d ${h % 24} h` : `${Math.floor(h / 24)} d`
}

/** bytes is "512 B", "31.8 kB" or "1.2 MB" (powers of 1000). */
export function bytes(n: number): string {
  if (n < 1000) return `${Math.round(n)} B`
  const [v, u] = n < 1e6 ? [n / 1e3, 'kB'] : [n / 1e6, 'MB']
  return `${v < 100 ? v.toFixed(1) : Math.round(v)} ${u}`
}

const num = (v: number) => (Number.isInteger(v) ? String(v) : v.toFixed(1))

type Metric = { label: string; format: (v: number) => string }
const metrics: Record<string, Metric> = {
  'sys.rssi': { label: 'Wi-Fi signal', format: (v) => `${num(v)} dBm` },
  'sys.net.rssi': { label: 'Wi-Fi signal', format: (v) => `${num(v)} dBm` },
  'sys.loop.cpu': { label: 'CPU', format: (v) => `${num(v)}%` },
  'sys.mem.free': { label: 'Free memory', format: bytes },
  'sys.mem.min': { label: 'Lowest free memory', format: bytes },
  'sys.net.rtt': { label: 'Round trip', format: duration },
  'sys.net.clat': { label: 'Command latency', format: duration },
  'sys.health.up': { label: 'Uptime', format: (v) => duration(v * 1000) },
}

/** metric names a telemetry key and formats its values; unknown keys keep their name and plain numbers. */
export function metric(key: string): Metric {
  const pin = /^(pin|adc)\.(\d+)$/.exec(key)
  if (pin?.[1] === 'pin') return { label: `Pin ${pin[2]}`, format: (v) => (v ? 'high' : 'low') }
  if (pin) return { label: `Pin ${pin[2]} (ADC)`, format: num }
  return metrics[key] ?? { label: key, format: num }
}

/** version shows a dev build stamp 0.0.0-dev.20261122122739 as "dev build, 22 Nov 2026, 5:27 pm". */
export function version(v: string): string {
  const m = /-dev\.(\d{4})(\d{2})(\d{2})(\d{2})(\d{2})(\d{2})$/.exec(v)
  return m ? `dev build, ${dateTime(Date.UTC(+m[1], +m[2] - 1, +m[3], +m[4], +m[5], +m[6]))}` : v
}
