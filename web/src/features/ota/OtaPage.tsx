import { useMutation, useQueryClient, useSuspenseQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { HardDriveDownload, Rocket } from 'lucide-react'
import { useState, type FormEvent } from 'react'
import { boards } from '@/api/boards'
import { ApiError } from '@/api/client'
import { firmwareKey, firmwareQuery, maxImage, rolloutsQuery, uploadFirmware } from '@/api/ota'
import { hasRole, useOrgId, useSession } from '@/app/session'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardDescription, CardHeader, CardPanel, CardTitle } from '@/components/ui/card'
import { Empty, EmptyHeader, EmptyMedia, EmptyTitle } from '@/components/ui/empty'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { NativeSelect } from '@/components/ui/native-select'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { RolloutProgress, statusText, statusVariant } from './RolloutPage'
import { bytes, When } from '@/lib/format'

const uploadErrors: Record<string, string> = {
  bad_signature: 'The signature does not match this image and the server’s OTA key. Sign the exact file you upload.',
  already_exists: 'This board already has an image with that version.',
  ota_disabled: 'OTA is off: the server has no OTA public key (ota.public_key_file).',
  body_too_large: 'The image is larger than 4 MiB.',
}

export const uploadError = (e: Error) => (e instanceof ApiError && uploadErrors[e.code]) || e.message

const fileOf = (form: HTMLFormElement, name: string) => (form.elements.namedItem(name) as HTMLInputElement | null)?.files?.[0]

export function OtaPage() {
  const orgId = useOrgId()
  const canUpload = hasRole(useSession(), 'admin')
  const { data: images } = useSuspenseQuery(firmwareQuery(orgId))
  const { data: rollouts } = useSuspenseQuery(rolloutsQuery(orgId))
  return (
    <div className="space-y-6">
      <h1 className="font-semibold text-2xl">OTA</h1>
      {canUpload && <UploadForm />}
      <section aria-labelledby="images" className="space-y-2">
        <h2 id="images" className="font-medium">
          Firmware images
        </h2>
        {images.length === 0 ? (
          <Empty className="rounded-xl border border-dashed">
            <EmptyHeader>
              <EmptyMedia variant="icon">
                <HardDriveDownload />
              </EmptyMedia>
              <EmptyTitle>No images yet.</EmptyTitle>
            </EmptyHeader>
          </Empty>
        ) : (
          <Card className="overflow-hidden py-0">
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>Board</TableHead>
                  <TableHead>Version</TableHead>
                  <TableHead>Size</TableHead>
                  <TableHead>SHA-256</TableHead>
                  <TableHead>Uploaded</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {images.map((f) => (
                  <TableRow key={f.id}>
                    <TableCell>{f.board}</TableCell>
                    <TableCell>
                      <Link to="/ota/firmware/$id" params={{ id: f.id }} className="font-medium underline-offset-4 hover:underline">
                        {f.version}
                      </Link>
                    </TableCell>
                    <TableCell>{bytes(f.size)}</TableCell>
                    <TableCell>
                      <code title={f.sha256}>{f.sha256.slice(0, 12)}</code>
                    </TableCell>
                    <TableCell className="whitespace-nowrap"><When at={f.created_at} /></TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </Card>
        )}
      </section>
      <section aria-labelledby="rollouts" className="space-y-2">
        <h2 id="rollouts" className="font-medium">
          Rollouts
        </h2>
        {rollouts.length === 0 ? (
          <Empty className="rounded-xl border border-dashed">
            <EmptyHeader>
              <EmptyMedia variant="icon">
                <Rocket />
              </EmptyMedia>
              <EmptyTitle>No rollouts yet.</EmptyTitle>
            </EmptyHeader>
          </Empty>
        ) : (
          <Card className="overflow-hidden py-0">
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>Version</TableHead>
                  <TableHead>Board</TableHead>
                  <TableHead>Status</TableHead>
                  <TableHead>Progress</TableHead>
                  <TableHead>Started</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {rollouts.map((r) => (
                  <TableRow key={r.id}>
                    <TableCell>
                      <Link to="/ota/rollouts/$id" params={{ id: r.id }} className="font-medium underline-offset-4 hover:underline">
                        {r.version}
                      </Link>
                    </TableCell>
                    <TableCell>{r.board}</TableCell>
                    <TableCell>
                      <Badge variant={statusVariant(r.status)}>{statusText(r.status)}</Badge>
                    </TableCell>
                    <TableCell>
                      <RolloutProgress r={r} />
                    </TableCell>
                    <TableCell className="whitespace-nowrap"><When at={r.created_at} /></TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </Card>
        )}
      </section>
    </div>
  )
}

/** UploadForm sends an image signed elsewhere; the signing key never comes near the browser. */
function UploadForm() {
  const orgId = useOrgId()
  const qc = useQueryClient()
  const [local, setLocal] = useState<string>()
  const upload = useMutation({
    mutationFn: uploadFirmware,
    onSuccess: () => qc.invalidateQueries({ queryKey: firmwareKey(orgId) }),
  })
  const submit = (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault()
    const form = e.currentTarget
    const d = new FormData(form)
    // The file inputs are read directly: FormData is only needed for the text fields.
    const image = fileOf(form, 'image')
    const sig = fileOf(form, 'sig')
    if (!image || !sig) {
      setLocal('Choose the image and its .sig file.')
      return
    }
    if (image.size > maxImage) {
      setLocal(uploadErrors.body_too_large)
      return
    }
    setLocal(undefined)
    upload.mutate(
      { board: d.get('board') as string, version: d.get('version') as string, image, sig },
      { onSuccess: () => form.reset() },
    )
  }
  return (
    <section aria-labelledby="upload">
      <Card>
        <CardHeader>
          <CardTitle render={<h2 id="upload" />}>Upload image</CardTitle>
          <CardDescription>
            Sign the image first with <code>machiotsign sign -key &lt;key&gt;.pem &lt;image&gt;</code>. It writes{' '}
            <code>&lt;image&gt;.sig</code>. Keep the private key off this machine’s browser: only the image and the .sig are
            sent.
          </CardDescription>
        </CardHeader>
        <CardPanel>
          <form onSubmit={submit} className="flex flex-wrap items-end gap-3">
            <div className="grid gap-1.5">
              <Label htmlFor="ota-board">Board</Label>
              <NativeSelect id="ota-board" name="board" required>
                {boards.map((b) => (
                  <option key={b.id} value={b.id}>
                    {b.name}
                  </option>
                ))}
              </NativeSelect>
            </div>
            <div className="grid gap-1.5">
              <Label htmlFor="ota-version">Version</Label>
              <Input id="ota-version" name="version" required placeholder="1.2.0" />
            </div>
            <div className="grid gap-1.5">
              <Label htmlFor="ota-image">Image</Label>
              <Input id="ota-image" name="image" type="file" />
            </div>
            <div className="grid gap-1.5">
              <Label htmlFor="ota-sig">Signature (.sig)</Label>
              <Input id="ota-sig" name="sig" type="file" accept=".sig" />
            </div>
            <Button type="submit" disabled={upload.isPending}>
              Upload
            </Button>
          </form>
          {(local || upload.isError) && (
            <Alert variant="error" className="mt-4">
              <AlertDescription>{local ?? uploadError(upload.error!)}</AlertDescription>
            </Alert>
          )}
        </CardPanel>
      </Card>
    </section>
  )
}
