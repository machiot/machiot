import type { PanelTarget, PanelWidget } from '@/api/panels'

export const COLS = 12
export type SourceKind = 'pin' | 'telemetry' | 'presence' | 'loop' | 'param'
export type WidgetType = PanelWidget['type']

/** sourceOf is the target's one source kind (the server rejects targets with none or several). */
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

/** firstFree is the first place, row by row, where a w×h widget overlaps nothing. */
export function firstFree(widgets: readonly PanelWidget[], w: number, h: number): { x: number; y: number } {
  w = Math.min(w, COLS) // a wider widget would never fit and the loop would never end
  for (let y = 0; ; y++)
    for (let x = 0; x + w <= COLS; x++) if (!widgets.some((o) => overlaps(o.layout, { x, y, w, h }))) return { x, y }
}

/** newId is "w" plus one more than the highest wN in use. */
export function newId(widgets: readonly PanelWidget[]): string {
  const n = Math.max(0, ...widgets.map((w) => Number(/^w(\d+)$/.exec(w.id)?.[1] ?? 0)))
  return `w${n + 1}`
}

/** targetLabel names a target for headers and popovers. */
export function targetLabel(t: PanelTarget, deviceName: string): string {
  const s = sourceOf(t)
  const what = s === 'pin' ? `pin ${t.pin}` : s === 'telemetry' ? t.telemetry : s === 'param' ? t.param : s
  return `${deviceName} · ${what}`
}
