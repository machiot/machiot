import { useMutation, useQueryClient, useSuspenseQuery } from '@tanstack/react-query'
import { CircleAlert, TriangleAlert } from 'lucide-react'
import { useState } from 'react'
import { boardOf } from '@/api/boards'
import { conflicts, defaultRecipe, deployKey, deployQuery, deployRunning, emitsTelem, features, presetOf, presets, startDeploy, transports, type Feature, type Recipe } from '@/api/deploys'
import { deviceQuery } from '@/api/devices'
import { graphOf, loopQuery } from '@/api/loop'
import { hasRole, useOrgId, useSession } from '@/app/session'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Card, CardDescription, CardHeader, CardPanel, CardTitle } from '@/components/ui/card'
import { Label } from '@/components/ui/label'
import { NativeSelect } from '@/components/ui/native-select'
import { DeployProgress } from './DeployProgress'

/** Check is a native checkbox with its label; the browser's own control keeps it accessible and testable. */
function Check({ label, checked, disabled, onChange }: { label: string; checked: boolean; disabled?: boolean; onChange: (on: boolean) => void }) {
  return (
    <label className="flex items-center gap-2 text-sm has-disabled:opacity-60">
      <input type="checkbox" className="size-4 accent-primary" checked={checked} disabled={disabled} onChange={(e) => onChange(e.target.checked)} />
      {label}
    </label>
  )
}

/**
 * FirmwarePage is the Firmware tab: a recipe (preset, features, transport, log, build key, and the saved
 * loop) built by machiotd's fwbuild and flashed through OTA, and the device's latest deploy.
 */
export function FirmwarePage({ id }: { id: string }) {
  const orgId = useOrgId()
  const qc = useQueryClient()
  const { data: device } = useSuspenseQuery(deviceQuery(orgId, id))
  const { data: last } = useSuspenseQuery(deployQuery(orgId, id))
  const { data: loop } = useSuspenseQuery(loopQuery(orgId, id))
  const canBuild = hasRole(useSession(), 'operator') && device.status !== 'revoked'
  const canLoop = !!loop && !!boardOf(device.board)?.caps.includes('loop')
  const [r, setR] = useState<Recipe>(() => defaultRecipe(device.board, last))
  const [withLoop, setWithLoop] = useState(() => canLoop && !!last?.loop)
  const set = (x: Partial<Recipe>) => setR((r) => ({ ...r, ...x }))
  const toggle = (f: Feature, on: boolean) => set({ features: on ? [...r.features, f] : r.features.filter((x) => x !== f) })
  const bad = conflicts(r, withLoop, emitsTelem(graphOf(loop)))

  const build = useMutation({
    mutationFn: () => startDeploy(id, r, withLoop),
    onSuccess: (d) => qc.setQueryData(deployKey(orgId, id), d),
  })
  const preset = presetOf(r)
  return (
    <div className="space-y-4">
      <Card>
        <CardHeader>
          <CardTitle>Firmware</CardTitle>
          <CardDescription>Pick what this device's image carries, then build it and flash it over the air.</CardDescription>
        </CardHeader>
        <CardPanel className="space-y-4">
          <div className="flex flex-wrap gap-4">
            <div className="space-y-1">
              <Label htmlFor="fw-preset">Preset</Label>
              <NativeSelect
                id="fw-preset"
                value={preset}
                disabled={!canBuild}
                onChange={(e) => e.target.value !== 'custom' && set(presets[e.target.value as keyof typeof presets])}
              >
                <option value="minimal">Minimal</option>
                <option value="standard">Standard</option>
                {preset === 'custom' && <option value="custom">Custom</option>}
              </NativeSelect>
            </div>
            <div className="space-y-1">
              <Label htmlFor="fw-transport">Transport</Label>
              <NativeSelect id="fw-transport" value={r.transport} disabled={!canBuild} onChange={(e) => set({ transport: e.target.value as Recipe['transport'] })}>
                {transports.map((t) => (
                  <option key={t} value={t}>
                    {t.toUpperCase()}
                  </option>
                ))}
              </NativeSelect>
            </div>
          </div>
          <fieldset className="space-y-2">
            <legend className="mb-1 font-medium text-sm">Features</legend>
            {features.map((f) => (
              <Check key={f.id} label={f.label} checked={r.features.includes(f.id)} disabled={!canBuild} onChange={(on) => toggle(f.id, on)} />
            ))}
            <Check label="Debug log" checked={r.log === 1} disabled={!canBuild} onChange={(on) => set({ log: on ? 1 : 0 })} />
            <Check label="Build in the saved loop" checked={withLoop} disabled={!canBuild || !canLoop} onChange={setWithLoop} />
            <Check label="Accept build-key updates" checked={r.accept_build_key ?? true} disabled={!canBuild} onChange={(on) => set({ accept_build_key: on })} />
          </fieldset>
          {r.accept_build_key === false && (
            // role="status": Alert defaults to role="alert", which would compete with the build error alert.
            <Alert variant="warning" role="status">
              <TriangleAlert />
              <AlertDescription>
                This image takes only release-signed images afterwards: no more Build & flash or loop deploys from here until it is flashed over USB.
              </AlertDescription>
            </Alert>
          )}
          {bad.length > 0 && (
            <Alert variant="error">
              <CircleAlert />
              <AlertDescription>
                <ul aria-label="Conflicts">
                  {bad.map((m) => (
                    <li key={m}>{m}</li>
                  ))}
                </ul>
              </AlertDescription>
            </Alert>
          )}
          {build.isError && (
            <Alert variant="error" role="alert">
              <AlertDescription>{build.error.message}</AlertDescription>
            </Alert>
          )}
          {canBuild && (
            <Button disabled={bad.length > 0 || build.isPending || (!!last && deployRunning.has(last.stage))} onClick={() => build.mutate()}>
              Build & flash
            </Button>
          )}
        </CardPanel>
      </Card>
      {last && <DeployProgress deploy={last} />}
    </div>
  )
}
