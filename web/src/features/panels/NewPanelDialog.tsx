import { useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useState } from 'react'
import { createPanel, panelsKey } from '@/api/panels'
import { ApiError } from '@/api/client'
import { useOrgId } from '@/app/session'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Sheet, SheetFooter, SheetHeader, SheetPopup, SheetTitle } from '@/components/ui/sheet'
import { icons } from './icons'

export function NewPanelDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (o: boolean) => void }) {
  const qc = useQueryClient()
  const orgId = useOrgId()
  const nav = useNavigate()
  const [name, setName] = useState('')
  const [icon, setIcon] = useState('layout-grid')
  const [error, setError] = useState<string>()
  const [pending, setPending] = useState(false)
  // Closing, however it happens, clears the form for the next time.
  const change = (o: boolean) => {
    if (!o) { setName(''); setIcon('layout-grid'); setError(undefined) }
    onOpenChange(o)
  }
  async function submit(e: React.FormEvent) {
    e.preventDefault()
    setPending(true)
    try {
      const p = await createPanel({ name: name.trim(), icon })
      await qc.invalidateQueries({ queryKey: panelsKey(orgId) })
      change(false)
      void nav({ to: '/panels/$id', params: { id: p.id }, search: { edit: 1 } })
    } catch (err) {
      setError(err instanceof ApiError ? err.message : 'Could not create the panel')
    } finally {
      setPending(false)
    }
  }
  return (
    <Sheet open={open} onOpenChange={change}>
      <SheetPopup>
        <form onSubmit={submit} className="flex flex-col gap-4">
          <SheetHeader><SheetTitle>New panel</SheetTitle></SheetHeader>
          <div className="flex flex-col gap-2 px-6">
            <Label htmlFor="panel-name">Name</Label>
            <Input id="panel-name" required maxLength={64} value={name} onChange={(e) => setName(e.target.value)} />
            <fieldset className="flex flex-wrap gap-1" aria-label="Icon">
              {Object.entries(icons).map(([k, I]) => (
                <Button key={k} type="button" size="icon" variant={icon === k ? 'default' : 'ghost'} aria-label={k} aria-pressed={icon === k} onClick={() => setIcon(k)}>
                  <I />
                </Button>
              ))}
            </fieldset>
            {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
          </div>
          <SheetFooter><Button type="submit" disabled={pending}>Create</Button></SheetFooter>
        </form>
      </SheetPopup>
    </Sheet>
  )
}
