import { useState } from 'react'
import { Input } from '@/components/ui/input'
import { cn } from '@/lib/utils'
import { accent } from './OpNode'
import { groups, ops } from './ops'

/** Palette lists the node types by group, filtered by the search box; a click adds one to the canvas. */
export function Palette({ onAdd }: { onAdd: (type: string) => void }) {
  const [q, setQ] = useState('')
  const match = (s: string) => s.toLowerCase().includes(q.trim().toLowerCase())
  const shown = ops.filter((o) => match(o.title) || match(o.hint) || match(o.name))
  return (
    <nav aria-label="Palette" className="flex flex-col gap-3 overflow-hidden rounded-2xl border bg-card p-3 lg:h-[65vh]">
      <Input aria-label="Find a node" placeholder="Find a node…" value={q} onChange={(e) => setQ(e.target.value)} />
      <div className="-mx-1 space-y-3 overflow-y-auto px-1">
        {groups.map((g) => {
          const in_ = shown.filter((o) => o.group === g)
          if (!in_.length) return null
          return (
            <section key={g} aria-label={g}>
              <h3 className="mb-1 flex items-center gap-1.5 font-medium text-muted-foreground text-xs">
                <span className={cn('size-2 rounded-full', accent[g])} />
                {g}
              </h3>
              <div className="space-y-0.5">
                {in_.map((o) => (
                  <button
                    key={o.name}
                    type="button"
                    title={o.hint}
                    className="block w-full rounded-md px-2 py-1 text-left hover:bg-accent focus-visible:outline-2 focus-visible:outline-ring"
                    onClick={() => onAdd(o.name)}
                  >
                    <span className="block text-sm">{o.title}</span>
                    <span aria-hidden className="block truncate text-muted-foreground text-xs">{o.hint}</span>
                  </button>
                ))}
              </div>
            </section>
          )
        })}
        {!shown.length && <p className="text-muted-foreground text-sm">No node matches.</p>}
      </div>
    </nav>
  )
}
