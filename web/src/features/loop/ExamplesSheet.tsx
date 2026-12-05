import { useMemo, useRef, useState } from 'react'
import type { Board } from '@/api/boards'
import type { Graph } from '@/api/loop'
import { Button } from '@/components/ui/button'
import { Sheet, SheetDescription, SheetHeader, SheetPanel, SheetPopup, SheetTitle, SheetTrigger } from '@/components/ui/sheet'
import { exampleFor, examples, type Example } from './examples'
import { titleOf } from './ops'

/** ExamplesSheet lists the ready-made loops that fit board, wired to its pins; onPick gets the one chosen. */
export function ExamplesSheet({ board, disabled, onPick }: { board: Board | undefined; disabled?: boolean; onPick: (ex: Example, g: Graph) => void }) {
  const [open, setOpen] = useState(false)
  const fit = useMemo(() => board ? examples.flatMap((ex) => {
    const g = exampleFor(ex, board)
    return g ? [{ ...ex, g }] : []
  }) : [], [board])
  // The pick runs once the sheet has closed, so a confirm it opens keeps focus instead of losing it to the trigger.
  const picked = useRef<() => void>(undefined)
  return (
    <Sheet open={open} onOpenChange={setOpen} onOpenChangeComplete={(o) => {
      if (!o) picked.current?.()
      picked.current = undefined
    }}>
      <SheetTrigger render={<Button variant="ghost" disabled={disabled || !fit.length} />}>Examples</SheetTrigger>
      <SheetPopup>
        <SheetHeader>
          <SheetTitle>Examples</SheetTitle>
          <SheetDescription>
            Ready-made loops on this board's pins. One replaces the canvas; check its pins match your wiring, then save or deploy it.
          </SheetDescription>
        </SheetHeader>
        <SheetPanel>
          <ul aria-label="Examples" className="space-y-2">
            {fit.map((ex) => (
              <li key={ex.id} className="rounded-xl border p-3">
                <div className="flex items-start justify-between gap-3">
                  <div>
                    <h3 className="font-medium text-sm">{ex.title}</h3>
                    <p className="mt-0.5 text-muted-foreground text-xs">{ex.about}</p>
                    <p className="mt-1 text-[11px] text-muted-foreground">Uses: {[...new Set(ex.g.nodes.map((n) => titleOf(n.type)))].join(', ')}</p>
                  </div>
                  <Button
                    size="sm"
                    variant="outline"
                    aria-label={`Use ${ex.title}`}
                    onClick={() => {
                      picked.current = () => onPick(ex, ex.g)
                      setOpen(false)
                    }}
                  >
                    Use
                  </Button>
                </div>
              </li>
            ))}
          </ul>
        </SheetPanel>
      </SheetPopup>
    </Sheet>
  )
}
