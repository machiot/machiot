import { Button } from '@/components/ui/button'
import { Sheet, SheetHeader, SheetPanel, SheetPopup, SheetTitle } from '@/components/ui/sheet'
import type { WidgetType } from './doc'
import { specs } from './widgets/registry'

export function AddWidgetSheet({ open, onOpenChange, onPick }: { open: boolean; onOpenChange: (o: boolean) => void; onPick: (t: WidgetType) => void }) {
  const groups = [['Display', 'display'], ['Control', 'control'], ['Layout', 'layout']] as const
  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetPopup>
        <SheetHeader><SheetTitle>Add widget</SheetTitle></SheetHeader>
        <SheetPanel className="space-y-4">
          {groups.map(([label, kind]) => (
            <section key={kind} aria-label={label}>
              <h3 className="mb-2 text-sm font-medium">{label}</h3>
              <div className="grid grid-cols-2 gap-2">
                {(Object.keys(specs) as WidgetType[]).filter((t) => specs[t].kind === kind).map((t) => (
                  <Button key={t} variant="outline" onClick={() => { onPick(t); onOpenChange(false) }}>{specs[t].label}</Button>
                ))}
              </div>
            </section>
          ))}
        </SheetPanel>
      </SheetPopup>
    </Sheet>
  )
}
