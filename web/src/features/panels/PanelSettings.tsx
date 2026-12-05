import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { deletePanel, orderPanels, panelsKey, panelsQuery } from '@/api/panels'
import { useOrgId } from '@/app/session'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Sheet, SheetHeader, SheetPanel, SheetPopup, SheetTitle } from '@/components/ui/sheet'
import { useConfirm } from '@/hooks/use-confirm'
import { icons } from './icons'

/** PanelSettings edits the panel's name and icon (into the draft) and, immediately, its place in the sidebar or its existence. */
export function PanelSettings({ id, open, onOpenChange, name, icon, setMeta, beforeLeave }: {
  id: string; open: boolean; onOpenChange: (o: boolean) => void; name: string; icon: string
  setMeta: (m: { name?: string; icon?: string }) => void
  beforeLeave: () => void // lets the unsaved-changes guard stand aside once the panel is gone
}) {
  const orgId = useOrgId()
  const qc = useQueryClient()
  const nav = useNavigate()
  const confirm = useConfirm()
  const panels = useQuery(panelsQuery(orgId)).data ?? []
  const at = panels.findIndex((p) => p.id === id)
  async function swap(by: number) {
    const ids = panels.map((p) => p.id)
    ;[ids[at], ids[at + by]] = [ids[at + by], ids[at]]
    await orderPanels(ids)
    await qc.invalidateQueries({ queryKey: panelsKey(orgId) })
  }
  async function del() {
    if (!(await confirm.ask({ title: 'Delete this panel?', description: 'Widgets on it are lost.', action: 'Delete', destructive: true }))) return
    await deletePanel(id)
    beforeLeave()
    await qc.invalidateQueries({ queryKey: panelsKey(orgId) })
    void nav({ to: '/devices' })
  }
  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetPopup>
        <SheetHeader><SheetTitle>Panel settings</SheetTitle></SheetHeader>
        <SheetPanel className="space-y-4">
          <div className="space-y-1">
            <Label htmlFor="settings-name">Name</Label>
            <Input id="settings-name" maxLength={64} value={name} onChange={(e) => setMeta({ name: e.target.value })} />
          </div>
          <fieldset className="flex flex-wrap gap-1" aria-label="Icon">
            {Object.entries(icons).map(([k, I]) => (
              <Button key={k} type="button" size="icon" variant={icon === k ? 'default' : 'ghost'} aria-label={k} aria-pressed={icon === k} onClick={() => setMeta({ icon: k })}>
                <I />
              </Button>
            ))}
          </fieldset>
          <div className="flex gap-2">
            <Button variant="outline" disabled={at <= 0} onClick={() => void swap(-1)}>Move up</Button>
            <Button variant="outline" disabled={at < 0 || at >= panels.length - 1} onClick={() => void swap(1)}>Move down</Button>
          </div>
          <Button variant="destructive" onClick={() => void del()}>Delete</Button>
          {confirm.dialog}
        </SheetPanel>
      </SheetPopup>
    </Sheet>
  )
}
