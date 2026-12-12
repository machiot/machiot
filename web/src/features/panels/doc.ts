import type { PanelTarget, PanelWidget } from '@/api/panels'

export const COLS = 12
export type SourceKind = 'pin' | 'telemetry' | 'presence' | 'loop' | 'param'
export type WidgetType = PanelWidget['type']

export function sourceOf(t: PanelTarget): SourceKind | undefined {
  if (t.pin !== undefined) return 'pin'
  if (t.telemetry) return 'telemetry'
  if (t.presence) return 'presence'
  if (t.loop) return 'loop'
  if (t.param) return 'param'
  return undefined
}

const overlaps = (a: PanelWidget['layout'], b: PanelWidget['layout']) =>
  a.x < b.x + b.w && b.x < a.x + a.w && a.y < b.y + b.h && b.y < a.y + a.h

export function firstFree(widgets: readonly PanelWidget[], w: number, h: number): { x: number; y: number } {
  w = Math.min(w, COLS)
  for (let y = 0; ; y++)
    for (let x = 0; x + w <= COLS; x++) if (!widgets.some((o) => overlaps(o.layout, { x, y, w, h }))) return { x, y }
}

export function newId(widgets: readonly PanelWidget[]): string {
  const n = Math.max(0, ...widgets.map((w) => Number(/^w(\d+)$/.exec(w.id)?.[1] ?? 0)))
  return `w${n + 1}`
}

export function targetLabel(t: PanelTarget, deviceName: string): string {
  const s = sourceOf(t)
  const what = s === 'pin' ? `pin ${t.pin}` : s === 'telemetry' ? t.telemetry : s === 'param' ? t.param : s
  return `${deviceName} · ${what}`
}
