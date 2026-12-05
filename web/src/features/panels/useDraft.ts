import { useState } from 'react'
import type { Panel, PanelWidget } from '@/api/panels'
import { COLS, firstFree, newId, type WidgetType } from './doc'
import { specs } from './widgets/registry'

type Draft = { name: string; icon: string; doc: { widgets: PanelWidget[] } }
const of = (p: Panel): Draft => ({ name: p.name, icon: p.icon, doc: structuredClone(p.doc) })
// version is the one the editor loaded, for the conflict check; a background refetch must not move it.
const presets = { S: [3, 2], M: [4, 3], L: [6, 4], Wide: [12, 3] } as const

/** useDraft holds a panel's unsaved edits; the server copy refetching underneath never touches it. */
export function useDraft(panel: Panel) {
  const [base, setBase] = useState(() => JSON.stringify(of(panel)))
  const [draft, setDraft] = useState<Draft>(() => of(panel))
  const [version, setVersion] = useState(panel.version)
  const widgets = (f: (ws: PanelWidget[]) => PanelWidget[]) => setDraft((d) => ({ ...d, doc: { widgets: f(d.doc.widgets) } }))
  const lay = (id: string, f: (l: PanelWidget['layout'], w: PanelWidget) => PanelWidget['layout']) =>
    widgets((ws) => ws.map((w) => (w.id === id ? { ...w, layout: f(w.layout, w) } : w)))
  const clampX = (x: number, w: number) => Math.max(0, Math.min(COLS - w, x))

  return {
    draft,
    version,
    dirty: JSON.stringify(draft) !== base,
    add(type: WidgetType): string {
      const [w, h] = specs[type].size
      const id = newId(draft.doc.widgets)
      widgets((ws) => [...ws, { id, type, title: specs[type].label, layout: { ...firstFree(ws, w, h), w, h }, targets: [] }])
      return id
    },
    update: (id: string, patch: Partial<PanelWidget>) => widgets((ws) => ws.map((w) => (w.id === id ? { ...w, ...patch } : w))),
    remove: (id: string) => widgets((ws) => ws.filter((w) => w.id !== id)),
    duplicate: (id: string) =>
      widgets((ws) => {
        const src = ws.find((w) => w.id === id)
        if (!src) return ws
        return [...ws, { ...structuredClone(src), id: newId(ws), layout: { ...firstFree(ws, src.layout.w, src.layout.h), w: src.layout.w, h: src.layout.h } }]
      }),
    move: (id: string, dx: number, dy: number) => lay(id, (l) => ({ ...l, x: clampX(l.x + dx, l.w), y: Math.max(0, l.y + dy) })),
    size: (id: string, p: keyof typeof presets) =>
      lay(id, (l, w) => {
        const nw = Math.max(presets[p][0], specs[w.type].minSize[0]), nh = Math.max(presets[p][1], specs[w.type].minSize[1])
        return { ...l, w: nw, h: nh, x: clampX(l.x, nw) }
      }),
    layout: (items: { i: string; x: number; y: number; w: number; h: number }[]) =>
      widgets((ws) => ws.map((w) => {
        const l = items.find((i) => i.i === w.id)
        const c = w.layout
        // RGL reports the layout it was given on mount; that must not touch the draft.
        return !l || (l.x === c.x && l.y === c.y && l.w === c.w && l.h === c.h) ? w : { ...w, layout: { x: l.x, y: l.y, w: l.w, h: l.h } }
      })),
    setMeta: (m: { name?: string; icon?: string }) => setDraft((d) => ({ ...d, ...m })),
    reset(p: Panel) {
      setBase(JSON.stringify(of(p)))
      setDraft(of(p))
      setVersion(p.version)
    },
  }
}
