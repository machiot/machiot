import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useState, type FormEvent } from 'react'
import { renderSVG } from 'uqr'
import { boardOf, boards, type Board } from '@/api/boards'
import { createProvisioningToken, devicesKey, getDeviceSetup, getFirmwareImage, listWifiNetworks } from '@/api/devices'
import { ApiError } from '@/api/client'
import { desktopTasksQuery, taskDetail } from '@/api/desktop'
import { hasRole, useSession } from '@/app/session'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Card, CardDescription, CardHeader, CardPanel, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { NativeSelect } from '@/components/ui/native-select'
import { Progress } from '@/components/ui/progress'
import { time } from '@/lib/format'
import { canFlash, flashAndSetup } from './usbFlash'

/** AddDevicePage is the wizard: board → one-time token and QR code → connection steps. */
export function AddDevicePage() {
  const session = useSession()
  const qc = useQueryClient()
  const navigate = useNavigate()
  const [board, setBoard] = useState(boards[0]?.id ?? '')
  const [name, setName] = useState('')
  // The token stays in this mutation's result, in memory, and leaves with the page.
  const create = useMutation({ mutationFn: createProvisioningToken })
  const setup = useQuery({ queryKey: ['device-setup'], queryFn: getDeviceSetup, enabled: hasRole(session, 'admin') })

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
  // server.public_url: in desktop mode this page is on localhost, which a board cannot reach.
  const server = setup.data?.server_url || location.origin

  return (
    <section className="max-w-xl space-y-4">
      <h1 className="font-medium text-2xl">Add device</h1>
      {!t ? (
        <Card>
          <CardPanel>
            <form onSubmit={submit} className="space-y-4">
              <h2 className="font-medium text-lg leading-none">1. Board</h2>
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
      ) : null}
      {!t && b?.network?.includes('wifi') && <UsbSetup board={b} name={name} />}
      {!t ? null : (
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
                  {setup.data?.ca && (
                    <li>
                      This server uses its own certificate, which the Wi-Fi portal cannot give the board, so the board
                      will not connect this way. Use Flash over USB on the previous step instead.
                    </li>
                  )}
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

/** firmwareWhenReady gets the board's image, waiting while desktop mode still installs its builder. */
async function firmwareWhenReady(board: string) {
  for (;;) {
    try {
      return await getFirmwareImage(board)
    } catch (e) {
      if (!(e instanceof ApiError && e.code === 'builder_installing')) throw e
      await new Promise((r) => setTimeout(r, 3000))
    }
  }
}

const OTHER = '<other network, not in this list: type its name>' // select value; longer than any SSID (32 bytes), so it never collides

/** UsbSetup flashes the board over Web Serial and registers it in one go: token, firmware, Wi-Fi, server. */
function UsbSetup({ board, name }: { board: Board; name: string }) {
  const session = useSession()
  const qc = useQueryClient()
  const navigate = useNavigate()
  const [ssid, setSsid] = useState('')
  const [password, setPassword] = useState('')
  const [status, setStatus] = useState<{ message: string; percent?: number }>()
  const wifi = useQuery({ queryKey: ['wifi-networks'], queryFn: listWifiNetworks, enabled: canFlash })
  const networks = wifi.data ?? []
  const [other, setOther] = useState(false) // picked "Other network…" in the scanned list
  // Also type when the name isn't listed (typed before the scan came back, or gone from a rescan),
  // so the select never shows a network other than the one that gets flashed.
  const typing = other || networks.length === 0 || (ssid !== '' && !networks.includes(ssid))
  const [fetching, setFetching] = useState(false)
  // Desktop mode: what the server is downloading or building for this firmware, as bars.
  const tasks = useQuery({ ...desktopTasksQuery(fetching ? 1000 : false), enabled: fetching })
  const run = useMutation({
    mutationFn: async () => {
      const port = await navigator.serial.requestPort() // first: the browser allows it only right after the click
      setStatus({ message: 'Getting the firmware (the first time builds or downloads it, which can take several minutes)…' })
      setFetching(true)
      const [tok, setup, fw] = await Promise.all([
        createProvisioningToken({ board: board.id, name: name.trim() || undefined }),
        getDeviceSetup(),
        firmwareWhenReady(board.id),
      ]).finally(() => setFetching(false))
      const answers = { ssid, password, server: setup.server_url, token: tok.token, ca: setup.ca }
      return flashAndSetup(port, board.mcu ?? '', fw.image, answers, (message, percent) => setStatus({ message, percent }))
    },
    onSuccess: (id) => {
      void qc.invalidateQueries({ queryKey: devicesKey(session.user.org_id), exact: true })
      void navigate({ to: '/devices/$id', params: { id } })
    },
    onSettled: () => setStatus(undefined),
  })
  const error = run.error?.name === 'NotFoundError' ? 'No board was selected.' : run.error?.message

  return (
    <Card>
      <CardHeader>
        <CardTitle render={<h2 />}>Or flash over USB</CardTitle>
        <CardDescription>
          Plug the {board.name} into this computer. The dashboard installs the firmware, sets the Wi-Fi and adds the
          board, in one go. This erases everything on the board.
        </CardDescription>
      </CardHeader>
      <CardPanel>
        {!canFlash ? (
          <p className="text-sm">To flash over USB, open this page in Chrome or Edge on a computer.</p>
        ) : (
          <form
            className="space-y-4"
            onSubmit={(e) => {
              e.preventDefault()
              run.mutate()
            }}
          >
            <div className="grid gap-1.5">
              <Label htmlFor={networks.length ? 'usb-network' : 'usb-ssid'}>Wi-Fi name</Label>
              {networks.length > 0 && (
                <NativeSelect
                  id="usb-network"
                  className="w-full"
                  required
                  value={typing ? OTHER : ssid}
                  onChange={(e) => {
                    const v = e.target.value
                    setOther(v === OTHER)
                    setSsid(v === OTHER ? '' : v)
                  }}
                >
                  <option value="" disabled>
                    Choose a network
                  </option>
                  {networks.map((n) => (
                    <option key={n} value={n}>
                      {n}
                    </option>
                  ))}
                  <option value={OTHER}>Other network…</option>
                </NativeSelect>
              )}
              {typing && (
                <Input
                  id="usb-ssid"
                  aria-label={networks.length ? 'Network name' : undefined}
                  required
                  maxLength={32}
                  autoComplete="off"
                  autoFocus={other}
                  placeholder={networks.length ? 'Type the network name' : undefined}
                  value={ssid}
                  onChange={(e) => setSsid(e.target.value)}
                />
              )}
            </div>
            <div className="grid gap-1.5">
              <Label htmlFor="usb-pass">Wi-Fi password</Label>
              <Input
                id="usb-pass"
                type="password"
                // Not a login: keep the browser's password manager from filling a saved site password here.
                autoComplete="new-password"
                data-1p-ignore
                data-lpignore="true"
                pattern=".{8,63}"
                title="Empty for an open network, otherwise 8 to 63 characters"
                placeholder="Empty for an open network"
                value={password}
                onChange={(e) => setPassword(e.target.value)}
              />
            </div>
            {status && (
              <div className="space-y-3" role="status">
                <Progress label={status.message} value={status.percent} max={status.percent === undefined ? undefined : 100} />
                {fetching &&
                  tasks.data
                    ?.filter((t) => t.state === 'running')
                    .map((t) => <Progress key={t.id} label={t.label} value={t.done} max={t.total} detail={taskDetail(t)} />)}
              </div>
            )}
            {error && (
              <Alert variant="error">
                <AlertDescription>{error}</AlertDescription>
              </Alert>
            )}
            <Button type="submit" disabled={run.isPending}>
              Flash and add
            </Button>
          </form>
        )}
      </CardPanel>
    </Card>
  )
}
