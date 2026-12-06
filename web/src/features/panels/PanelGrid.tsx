import ReactGridLayout, { useContainerWidth } from 'react-grid-layout'
import 'react-grid-layout/css/styles.css'
import 'react-resizable/css/styles.css'
import type { PanelWidget } from '@/api/panels'
import { useIsMobile } from '@/hooks/use-media-query'
import { COLS } from './doc'
import { specs } from './widgets/registry'
import { widgets as components } from './widgets'

export type GridItem = { i: string; x: number; y: number; w: number; h: number }
const ROW = 64 // px per grid row

/** PanelGrid lays widgets out on the 12-column grid; on phones, one column in saved order, view only. */
export function PanelGrid({ items, editing, onLayout, render, view }: {
  items: PanelWidget[]
  editing: boolean
  onLayout?: (l: GridItem[]) => void
  render?: (w: PanelWidget, body: React.ReactElement) => React.ReactElement // edit-mode chrome (Task 11)
  view?: (w: PanelWidget) => React.ReactElement // replaces the widget component (the public page)
}) {
  const mobile = useIsMobile()
  items = items.filter((w) => components[w.type]) // a type from a newer server has no component here
  const { width, containerRef, mounted } = useContainerWidth()
  const body = (w: PanelWidget) => {
    const C = components[w.type]
    const el = view ? view(w) : <C widget={w} editing={editing} />
    return render ? render(w, el) : el
  }
  if (mobile) {
    const ordered = [...items].sort((a, b) => a.layout.y - b.layout.y || a.layout.x - b.layout.x)
    return <div className="flex flex-col gap-3">{ordered.map((w) => <div key={w.id} style={{ minHeight: w.layout.h * ROW }}>{body(w)}</div>)}</div>
  }
  const layout = items.map((w) => ({ i: w.id, ...w.layout, minW: specs[w.type].minSize[0], minH: specs[w.type].minSize[1] }))
  return (
    <div ref={containerRef}>
      {mounted && (
        <ReactGridLayout width={width} layout={layout} gridConfig={{ cols: COLS, rowHeight: ROW }}
          dragConfig={{ enabled: editing, cancel: 'button,input,[role=slider],[role=switch]' }}
          resizeConfig={{ enabled: editing }}
          onLayoutChange={(l) => editing && onLayout?.(l.map(({ i, x, y, w, h }) => ({ i, x, y, w, h })))}>
          {items.map((w) => <div key={w.id}>{body(w)}</div>)}
        </ReactGridLayout>
      )}
    </div>
  )
}
