import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Download, ExternalLink, RotateCw, X } from 'lucide-react'
import { useState } from 'react'
import { desktopTasksQuery, taskDetail } from '@/api/desktop'
import { downloadUpdate, installUpdate, updatesKey, updatesQuery, type UpdateStatus } from '@/api/updates'
import { hasRole, useSession } from '@/app/session'
import { Alert, AlertAction, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Progress } from '@/components/ui/progress'
import { useConfirm } from '@/hooks/use-confirm'

const dismissedKey = 'machiot.dismissedUpdate'

function getDismissed(): string {
  try {
    return sessionStorage.getItem(dismissedKey) ?? ''
  } catch {
    return ''
  }
}

function setDismissed(v: string): void {
  try {
    sessionStorage.setItem(dismissedKey, v)
  } catch {
    // ignore storage failures
  }
}

/** UpdateBanner notifies admins when a newer GitHub release is available, downloading, or ready to install. */
export function UpdateBanner() {
  const session = useSession()
  const isAdmin = hasRole(session, 'admin')
  const qc = useQueryClient()
  const confirm = useConfirm()
  const [dismissed, setDismissedState] = useState(getDismissed)

  const { data: u } = useQuery(updatesQuery(isAdmin))
  const downloading = u?.state === 'downloading'
  const tasks = useQuery({ ...desktopTasksQuery(downloading ? 1000 : false), enabled: downloading })
  const dlTask = (tasks.data ?? []).find((t) => t.id === 'update' && t.state === 'running')

  const dl = useMutation({
    mutationFn: downloadUpdate,
    onSuccess: (next) => qc.setQueryData(updatesKey, next),
  })
  const inst = useMutation({
    mutationFn: installUpdate,
    onSuccess: (res) => {
      if (res.restarting) {
        qc.setQueryData<UpdateStatus | null>(updatesKey, (prev) => (prev ? { ...prev, state: 'installing' } : prev))
      }
    },
  })

  if (!isAdmin || !u || !u.latest_version) return null
  const active = u.state === 'available' || u.state === 'downloading' || u.state === 'downloaded' || u.state === 'installing'
  if (!active) return null
  if (dismissed === u.latest_version && u.state !== 'downloading' && u.state !== 'installing') return null

  const ver = `v${u.latest_version}`
  const dismiss = () => {
    setDismissed(u.latest_version!)
    setDismissedState(u.latest_version!)
  }

  async function onInstall() {
    const ok = await confirm.ask({
      title: `Install Machiot ${ver}?`,
      description: 'Machiot will close so the installer can update the app. Start Machiot again when setup finishes.',
      action: 'Install update',
    })
    if (ok) inst.mutate()
  }

  const variant = u.state === 'downloaded' ? 'success' : 'info'

  return (
    <>
      {confirm.dialog}
      <Alert variant={variant} className="mb-4">
        <AlertTitle>
          {u.state === 'available' && `Machiot ${ver} is available`}
          {u.state === 'downloading' && `Downloading Machiot ${ver}`}
          {u.state === 'downloaded' && `Machiot ${ver} is ready to install`}
          {u.state === 'installing' && `Starting installer for Machiot ${ver}…`}
        </AlertTitle>
        <AlertDescription>
          {u.state === 'available' && (
            <span>
              {u.asset_name ? `Release ${u.asset_name} is ready to download.` : 'A new release is available on GitHub.'}
            </span>
          )}
          {u.state === 'downloading' && (
            <Progress
              label={dlTask?.label ?? `Downloading ${u.asset_name ?? ver}`}
              value={dlTask?.done ?? 0}
              max={dlTask?.total ?? u.asset_size ?? 0}
              detail={dlTask ? taskDetail(dlTask) : undefined}
            />
          )}
          {u.state === 'downloaded' && !u.can_install && (
            <span>
              Downloaded to <code className="break-all">{u.downloaded_path}</code>
              {u.install_command && (
                <>
                  {' · '}Install with <code className="break-all">{u.install_command}</code>
                </>
              )}
            </span>
          )}
          {u.state === 'installing' && <span>Machiot is closing while the installer starts.</span>}
          {(dl.error || inst.error) && <span className="text-destructive">{(dl.error ?? inst.error)?.message}</span>}
        </AlertDescription>
        {u.state !== 'installing' && (
          <AlertAction className="items-center">
            {u.release_url && (
              <Button size="sm" variant="ghost" render={<a href={u.release_url} target="_blank" rel="noreferrer" />}>
                Release notes
                <ExternalLink />
              </Button>
            )}
            {u.state === 'available' && (
              <Button size="sm" onClick={() => dl.mutate()} disabled={dl.isPending}>
                <Download />
                Download
              </Button>
            )}
            {u.state === 'downloaded' && u.can_install && (
              <Button size="sm" onClick={() => void onInstall()} disabled={inst.isPending}>
                <RotateCw />
                Install update
              </Button>
            )}
            {u.state !== 'downloading' && (
              <Button size="icon-sm" variant="ghost" aria-label="Dismiss update" onClick={dismiss}>
                <X />
              </Button>
            )}
          </AlertAction>
        )}
      </Alert>
    </>
  )
}
