import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useState, type FormEvent } from 'react'
import { renderSVG } from 'uqr'
import { boardOf, boards } from '@/api/boards'
import { createProvisioningToken, devicesKey } from '@/api/devices'
import { hasRole, useSession } from '@/app/session'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Card, CardDescription, CardHeader, CardPanel, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { NativeSelect } from '@/components/ui/native-select'
import { time } from '@/lib/format'

/** AddDevicePage is the wizard: board → one-time token and QR code → connection steps. */
export function AddDevicePage() {
  const session = useSession()
  const qc = useQueryClient()
  const navigate = useNavigate()
  const [board, setBoard] = useState(boards[0]?.id ?? '')
  const [name, setName] = useState('')
  // The token stays in this mutation's result, in memory, and leaves with the page.
  const create = useMutation({ mutationFn: createProvisioningToken })

  if (!hasRole(session, 'admin')) {
    return (
      <Alert variant="warning" className="max-w-xl">
        <AlertDescription>Only admins can add devices.</AlertDescription>
      </Alert>
    )
  }

  const submit = (e: FormEvent) => {
    e.preventDefault()
    create.mutate({ board, name: name.trim() || undefined })
  }
  const done = () => {
    create.reset()
    void qc.invalidateQueries({ queryKey: devicesKey(session.user.org_id), exact: true })
    void navigate({ to: '/devices' })
  }
  const t = create.data
  const b = boardOf(board)
  // ponytail: devices are told this page's origin. Behind a different public URL,
  // or with `npm run dev` (Vite proxies /api only), use the machiotd URL instead.
  const server = location.origin

  return (
    <section className="max-w-xl space-y-4">
      <h1 className="text-xl font-semibold">Add device</h1>
      {!t ? (
        <Card>
          <CardPanel>
            <form onSubmit={submit} className="space-y-4">
              <h2 className="font-medium">1. Board</h2>
              <div className="grid gap-1.5">
                <Label htmlFor="add-board">Board</Label>
                <NativeSelect id="add-board" value={board} onChange={(e) => setBoard(e.target.value)} required>
                  {boards.map((x) => (
                    <option key={x.id} value={x.id}>
                      {x.name}
                    </option>
                  ))}
                </NativeSelect>
              </div>
              <div className="grid gap-1.5">
                <Label htmlFor="add-name">Name</Label>
                <Input id="add-name" maxLength={64} placeholder="Optional" value={name} onChange={(e) => setName(e.target.value)} />
              </div>
              {create.isError && (
                <Alert variant="error">
                  <AlertDescription>{create.error.message}</AlertDescription>
                </Alert>
              )}
              <Button type="submit" disabled={create.isPending}>
                Create token
              </Button>
            </form>
          </CardPanel>
        </Card>
      ) : (
        <>
          <Card>
            <CardHeader>
              <CardTitle render={<h2 />}>2. One-time token</CardTitle>
              <CardDescription>
                Valid until {time(t.expires_at)}. It is shown only once.
              </CardDescription>
            </CardHeader>
            <CardPanel className="space-y-4">
              <div className="flex flex-wrap items-center gap-2">
                <code className="break-all rounded bg-muted px-2 py-1">{t.token}</code>
                <Button size="sm" variant="outline" onClick={() => void navigator.clipboard?.writeText(t.token)}>
                  Copy
                </Button>
              </div>
              {/* Dark on white in both themes, so phones can scan it. */}
              <div
                role="img"
                aria-label="QR code of the token"
                className="size-48 rounded bg-white p-2 [&>svg]:size-full"
                dangerouslySetInnerHTML={{ __html: renderSVG(t.token) }}
              />
            </CardPanel>
          </Card>
          <Card>
            <CardHeader>
              <CardTitle render={<h2 />}>3. Connect it</CardTitle>
            </CardHeader>
            <CardPanel className="space-y-4">
              {b?.network?.includes('wifi') ? (
                <ol className="list-decimal space-y-1 pl-5 text-sm">
                  <li>Flash the firmware for {b.name} and power the board on.</li>
                  <li>On a phone, join the Wi-Fi network machiot-setup-XXXXXX (the end is the board's MAC address).</li>
                  <li>
                    In the setup page, pick your Wi-Fi, set Server to <code>{server}</code> and Token to the token above.
                    Scan the QR code to copy the token.
                  </li>
                  <li>The board restarts, connects and appears in the fleet.</li>
                </ol>
              ) : (
                <p className="text-sm">
                  Open the board's serial console and enter the server <code>{server}</code> and the token above.
                </p>
              )}
              <p className="text-sm text-muted-foreground">
                No hardware yet? Run the simulator:{' '}
                <code className="break-all">
                  machiotsim --server {server} --token {t.token} --board {board}
                </code>
              </p>
            </CardPanel>
          </Card>
          <Button onClick={done}>Done</Button>
        </>
      )}
    </section>
  )
}
