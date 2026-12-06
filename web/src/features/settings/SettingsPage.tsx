import { useMutation, useQueryClient } from '@tanstack/react-query'
import { renderSVG } from 'uqr'
import { changePassword, disableTOTP, enableTOTP, meKey, setupTOTP } from '@/api/auth'
import { hasRole, useSession } from '@/app/session'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Card, CardDescription, CardHeader, CardPanel, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { extensionPanels } from '@/extensions'
import { UpdatesCard } from './UpdatesCard'

export function SettingsPage() {
  const session = useSession()
  const panels = extensionPanels().filter((p) => !p.minRole || hasRole(session, p.minRole))
  return (
    <div className="max-w-xl space-y-6">
      <h1 className="font-medium text-2xl">Settings</h1>
      {session.totp_setup_required && (
        <Alert variant="warning" role="status">
          <AlertDescription>
            Your organisation requires two-factor sign-in. Turn it on to use the dashboard.
          </AlertDescription>
        </Alert>
      )}
      <TwoFactor enabled={session.user.totp_enabled} />
      <ChangePassword twoFactor={session.user.totp_enabled} />
      {hasRole(session, 'admin') && <UpdatesCard />}
      {panels.map(({ id, title, component: Panel }) => (
        <Card key={id} render={<section aria-labelledby={`panel-${id}`} />}>
          <CardHeader>
            <CardTitle render={<h2 id={`panel-${id}`} />}>{title}</CardTitle>
          </CardHeader>
          <CardPanel>
            <Panel />
          </CardPanel>
        </Card>
      ))}
    </div>
  )
}

function CodeField({ id }: { id: string }) {
  return (
    <div className="grid max-w-[12rem] gap-1.5">
      <Label htmlFor={id}>Authenticator code</Label>
      <Input id={id} name="code" inputMode="numeric" autoComplete="one-time-code" pattern="[0-9]{6}" maxLength={6} required />
    </div>
  )
}

function TwoFactor({ enabled }: { enabled: boolean }) {
  const qc = useQueryClient()
  const refresh = () => qc.invalidateQueries({ queryKey: meKey })
  // The key stays in this result until the first code is accepted; gcTime 0 drops it on unmount.
  const setup = useMutation({ mutationFn: setupTOTP, gcTime: 0 })
  const enable = useMutation({ mutationFn: enableTOTP, onSuccess: async () => { await refresh(); setup.reset() } })
  const disable = useMutation({
    mutationFn: ({ password, code }: { password: string; code: string }) => disableTOTP(password, code),
    onSuccess: refresh,
  })
  const s = setup.data
  const error = setup.error ?? enable.error ?? disable.error

  const description = enabled
    ? 'Two-factor sign-in is on.'
    : !s
      ? 'Two-factor sign-in is off. With it on, each sign-in also asks for a code from an authenticator app.'
      : 'Scan this with your authenticator app, or type the key into it. Then enter the code it shows.'

  return (
    <Card render={<section aria-labelledby="two-factor" />}>
      <CardHeader>
        <CardTitle render={<h2 id="two-factor" />}>Two-factor sign-in</CardTitle>
        <CardDescription>{description}</CardDescription>
      </CardHeader>
      <CardPanel>
        {enabled ? (
          <form className="space-y-4" onSubmit={(e) => {
            e.preventDefault()
            const d = new FormData(e.currentTarget)
            disable.mutate({ password: String(d.get('password')), code: String(d.get('code')) })
          }}>
            <div className="grid max-w-sm gap-1.5">
              <Label htmlFor="off-password">Password</Label>
              <Input id="off-password" name="password" type="password" autoComplete="current-password" required />
            </div>
            <CodeField id="off-code" />
            <Button type="submit" variant="outline" disabled={disable.isPending}>Turn off</Button>
          </form>
        ) : !s ? (
          <form className="space-y-4" onSubmit={(e) => {
            e.preventDefault()
            setup.mutate(String(new FormData(e.currentTarget).get('password')))
          }}>
            <div className="grid max-w-sm gap-1.5">
              <Label htmlFor="setup-password">Password</Label>
              <Input id="setup-password" name="password" type="password" autoComplete="current-password" required />
            </div>
            <Button type="submit" disabled={setup.isPending}>Set up two-factor sign-in</Button>
          </form>
        ) : (
          <form className="space-y-4" onSubmit={(e) => {
            e.preventDefault()
            enable.mutate(String(new FormData(e.currentTarget).get('code')))
          }}>
            {/* Dark on white in both themes, so phones can scan it. */}
            <div
              role="img"
              aria-label="QR code for your authenticator app"
              className="size-48 rounded bg-white p-2 [&>svg]:size-full"
              dangerouslySetInnerHTML={{ __html: renderSVG(s.otpauth_url) }}
            />
            <p className="text-sm">Key: <code className="break-all">{s.secret}</code></p>
            <CodeField id="on-code" />
            <Button type="submit" disabled={enable.isPending}>Turn on</Button>
          </form>
        )}
        {error && (
          <Alert variant="error" className="mt-4">
            <AlertDescription>{error.message}</AlertDescription>
          </Alert>
        )}
      </CardPanel>
    </Card>
  )
}

function ChangePassword({ twoFactor }: { twoFactor: boolean }) {
  const change = useMutation({
    mutationFn: (v: { current: string; code: string; next: string }) => changePassword(v.current, v.code, v.next),
  })
  return (
    <Card render={<section aria-labelledby="password" />}>
      <CardHeader>
        <CardTitle render={<h2 id="password" />}>Password</CardTitle>
        <CardDescription>Changing it signs out your other sessions. API tokens keep working.</CardDescription>
      </CardHeader>
      <CardPanel>
        <form className="space-y-4" onSubmit={(e) => {
          e.preventDefault()
          const f = e.currentTarget
          const d = new FormData(f)
          change.mutate(
            { current: String(d.get('current')), code: String(d.get('code') ?? ''), next: String(d.get('new')) },
            { onSuccess: () => f.reset() },
          )
        }}>
          <div className="grid max-w-sm gap-1.5">
            <Label htmlFor="pw-current">Current password</Label>
            <Input id="pw-current" name="current" type="password" autoComplete="current-password" required />
          </div>
          {twoFactor && (
            <div className="grid max-w-[12rem] gap-1.5">
              <Label htmlFor="pw-code">Code from your authenticator</Label>
              <Input id="pw-code" name="code" inputMode="numeric" autoComplete="one-time-code" pattern="[0-9]{6}" maxLength={6} required />
            </div>
          )}
          <div className="grid max-w-sm gap-1.5">
            <Label htmlFor="pw-new">New password</Label>
            <Input id="pw-new" name="new" type="password" autoComplete="new-password" minLength={12} required />
          </div>
          <Button type="submit" disabled={change.isPending}>Change password</Button>
        </form>
        {change.isSuccess && (
          <Alert variant="success" className="mt-4">
            <AlertDescription>Password changed. Your other sessions are signed out.</AlertDescription>
          </Alert>
        )}
        {change.error && (
          <Alert variant="error" className="mt-4">
            <AlertDescription>{change.error.message}</AlertDescription>
          </Alert>
        )}
      </CardPanel>
    </Card>
  )
}
