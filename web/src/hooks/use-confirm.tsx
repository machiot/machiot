import { useRef, useState, type ReactElement } from 'react'
import {
  AlertDialog,
  AlertDialogClose,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogPopup,
  AlertDialogTitle,
} from '@/components/ui/alert-dialog'
import { Button } from '@/components/ui/button'

type Ask = { title: string; description?: string; action: string; destructive?: boolean }

export function useConfirm(): { ask: (q: Ask) => Promise<boolean>; dialog: ReactElement } {
  const [q, setQ] = useState<Ask>()
  const [open, setOpen] = useState(false)
  const resolve = useRef<(ok: boolean) => void>(undefined)
  const settle = (ok: boolean) => {
    resolve.current?.(ok)
    resolve.current = undefined
    setOpen(false)
  }
  const ask = (next: Ask) =>
    new Promise<boolean>((r) => {
      resolve.current?.(false)
      resolve.current = r
      setQ(next)
      setOpen(true)
    })
  const dialog = (
    <AlertDialog open={open} onOpenChange={(open) => !open && settle(false)}>
      <AlertDialogPopup>
        <AlertDialogHeader>
          <AlertDialogTitle>{q?.title}</AlertDialogTitle>
          {q?.description && <AlertDialogDescription>{q.description}</AlertDialogDescription>}
        </AlertDialogHeader>
        <AlertDialogFooter>
          <AlertDialogClose render={<Button variant="ghost" />}>Cancel</AlertDialogClose>
          <Button variant={q?.destructive ? 'destructive' : 'default'} onClick={() => settle(true)}>
            {q?.action}
          </Button>
        </AlertDialogFooter>
      </AlertDialogPopup>
    </AlertDialog>
  )
  return { ask, dialog }
}
