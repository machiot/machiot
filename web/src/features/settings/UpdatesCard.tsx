import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Download, ExternalLink, RefreshCw, RotateCw } from 'lucide-react'
import { desktopTasksQuery, taskDetail } from '@/api/desktop'
import { checkUpdates, downloadUpdate, installUpdate, setUpdatePrefs, updatesKey, updatesQuery, type UpdateStatus } from '@/api/updates'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Card, CardDescription, CardHeader, CardPanel, CardTitle } from '@/components/ui/card'
import { Label } from '@/components/ui/label'
import { Progress } from '@/components/ui/progress'
import { Switch } from '@/components/ui/switch'
import { useConfirm } from '@/hooks/use-confirm'
import { bytes, When } from '@/lib/format'

/** UpdatesCard lets admins check GitHub releases, download installers, and toggle automatic downloads. */
export function UpdatesCard() {
  const qc = useQueryClient()
  const confirm = useConfirm()
  const { data: u } = useQuery(updatesQuery(true))
  const downloading = u?.state === 'downloading'
  const tasks = useQuery({ ...desktopTasksQuery(downloading ? 1000 : false), enabled: downloading })
  const dlTask = (tasks.data ?? []).find((t) => t.id === 'update' && t.state === 'running')

  const check = useMutation({
    mutationFn: checkUpdates,
    onSuccess: (next) => qc.setQueryData(updatesKey, next),
  })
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
  const prefs = useMutation({
    mutationFn: setUpdatePrefs,
    onSuccess: (next) => qc.setQueryData(updatesKey, next),
  })

  if (!u) return null

  const ver = u.latest_version ? `v${u.latest_version}` : ''
  const err = check.error ?? dl.error ?? inst.error ?? prefs.error
  const errMsg = err?.message || (u.state === 'error' ? u.error : undefined)

  async function onInstall() {
    const ok = await confirm.ask({
      title: `Install Machiot ${ver}?`,
      description: 'Machiot will close so the installer can update the app. Start Machiot again when setup finishes.',
      action: 'Install update',
    })
    if (ok) inst.mutate()
  }

  return (
    <>
      {confirm.dialog}
      <Card render={<section aria-labelledby="updates" />}>
        <CardHeader>
          <CardTitle render={<h2 id="updates" />}>Updates</CardTitle>
          <CardDescription>
            Running version <code>{u.current_version}</code>
            {u.latest_version && (
              <>
                {' · '}Latest release <code>{ver}</code>
              </>
            )}
            {u.checked_at && (
              <>
                {' · '}Checked <When at={u.checked_at} />
              </>
            )}
          </CardDescription>
        </CardHeader>
        <CardPanel className="space-y-4">
          {u.enabled && (
            <div className="flex items-center justify-between gap-4">
              <div className="space-y-0.5">
                <Label htmlFor="auto-download-updates">Download updates automatically</Label>
                <p className="text-muted-foreground text-xs">
                  When off, Machiot asks before downloading new releases from GitHub.
                </p>
              </div>
              <Switch
                id="auto-download-updates"
                checked={u.auto_download}
                disabled={prefs.isPending}
                onCheckedChange={(on) => prefs.mutate(on)}
              />
            </div>
          )}

          {u.state === 'downloading' && (
            <Progress
              label={dlTask?.label ?? `Downloading ${u.asset_name ?? ver}`}
              value={dlTask?.done ?? 0}
              max={dlTask?.total ?? u.asset_size ?? 0}
              detail={dlTask ? taskDetail(dlTask) : undefined}
            />
          )}

          {u.state === 'downloaded' && u.downloaded_path && (
            <p className="text-muted-foreground text-sm">
              Downloaded <code className="break-all">{u.downloaded_path}</code>
              {u.asset_size ? ` (${bytes(u.asset_size)})` : ''}
              {!u.can_install && u.install_command && (
                <>
                  {'. '}Install with <code className="break-all">{u.install_command}</code>
                </>
              )}
            </p>
          )}

          {u.state === 'idle' && u.checked_at && !u.error && (
            <p className="text-muted-foreground text-sm">
              {u.current_version === 'dev'
                ? 'Development builds do not auto-update.'
                : 'You are on the latest release.'}
            </p>
          )}

          <div className="flex flex-wrap items-center gap-2">
            {u.enabled && (
              <Button
                variant="outline"
                disabled={check.isPending || u.state === 'checking' || u.state === 'downloading' || u.state === 'installing'}
                onClick={() => check.mutate()}
              >
                <RefreshCw />
                Check for updates
              </Button>
            )}
            {(u.state === 'available' || (u.state === 'error' && !!u.latest_version)) && (
              <Button onClick={() => dl.mutate()} disabled={dl.isPending}>
                <Download />
                {`Download ${ver}`}
              </Button>
            )}
            {u.state === 'downloaded' && u.can_install && (
              <Button onClick={() => void onInstall()} disabled={inst.isPending}>
                <RotateCw />
                {`Install ${ver}`}
              </Button>
            )}
            {u.release_url && (
              <Button variant="ghost" render={<a href={u.release_url} target="_blank" rel="noreferrer" />}>
                Release notes
                <ExternalLink />
              </Button>
            )}
          </div>

          {errMsg && (
            <Alert variant="error">
              <AlertDescription>{errMsg}</AlertDescription>
            </Alert>
          )}
        </CardPanel>
      </Card>
    </>
  )
}
