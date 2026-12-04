import { useQueryClient } from '@tanstack/react-query'
import { type ComponentProps, type FormEvent, useState } from 'react'
import { meKey, useLogin } from '@/api/auth'
import { ApiError, api, setCsrf, unwrap } from '@/api/client'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Logo } from '@/components/logo'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'

const messages: Record<string, string> = {
  invalid_credentials: 'Wrong email, password or code.',
  rate_limited: 'Too many attempts. Wait a minute and try again.',
  weak_password: 'Use a password of at least 12 characters.',
  invalid_email: 'Enter a valid email address.',
}

function Field({ id, label, ...props }: ComponentProps<'input'> & { id: string; label: string }) {
  return (
    <div className="grid gap-2">
      <Label htmlFor={id}>{label}</Label>
      <Input id={id} name={id} required {...props} />
    </div>
  )
}

/** LoginPage asks for email and password, then a TOTP code if 2FA is on. */
export function LoginPage({ onSignedIn }: { onSignedIn: () => void }) {
  const login = useLogin()
  const [needCode, setNeedCode] = useState(false)
  const [error, setError] = useState('')

  async function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault()
    const f = new FormData(e.currentTarget)
    setError('')
    try {
      await login.mutateAsync({
        email: String(f.get('email')),
        password: String(f.get('password')),
        totp: needCode ? String(f.get('totp')) : undefined,
      })
      onSignedIn()
    } catch (err) {
      if (err instanceof ApiError && err.code === 'totp_required') return setNeedCode(true)
      setError(err instanceof ApiError ? (messages[err.code] ?? err.message) : 'Cannot reach the server.')
    }
  }

  return (
    <main className="flex min-h-svh flex-col items-center justify-center gap-6 bg-muted p-4">
      <Logo className="text-2xl text-navy dark:text-white" />
      <Card className="w-full max-w-sm">
        <CardHeader>
          <CardTitle>Sign in</CardTitle>
        </CardHeader>
        <CardContent>
          <form onSubmit={submit} className="grid gap-4">
            <Field id="email" label="Email" type="email" autoComplete="username" />
            <Field id="password" label="Password" type="password" autoComplete="current-password" />
            {needCode && (
              <Field id="totp" label="Authenticator code" inputMode="numeric" autoComplete="one-time-code" pattern="[0-9]{6}" maxLength={6} autoFocus />
            )}
            {error && (
              <Alert variant="error">
                <AlertDescription>{error}</AlertDescription>
              </Alert>
            )}
            <Button type="submit" disabled={login.isPending}>{needCode ? 'Verify' : 'Sign in'}</Button>
          </form>
        </CardContent>
      </Card>
    </main>
  )
}

/**
 * CreateOwnerPage is the first start: no account exists yet, so whoever sits at this computer creates the
 * owner and is signed in. The server offers it only on the computer's own dashboard address.
 */
export function CreateOwnerPage({ onSignedIn }: { onSignedIn: () => void }) {
  const qc = useQueryClient()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  async function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault()
    const f = new FormData(e.currentTarget)
    const password = String(f.get('password'))
    if (password !== String(f.get('confirm'))) return setError('The passwords do not match.')
    setError('')
    setBusy(true)
    try {
      const s = unwrap(await api.POST('/api/v1/setup/owner', { body: { email: String(f.get('email')), password } }))
      setCsrf(s.csrf_token)
      qc.setQueryData(meKey, s)
      onSignedIn()
    } catch (err) {
      setError(err instanceof ApiError ? (messages[err.code] ?? err.message) : 'Cannot reach the server.')
    } finally {
      setBusy(false)
    }
  }

  return (
    <main className="flex min-h-svh flex-col items-center justify-center gap-6 bg-muted p-4">
      <Logo className="text-2xl text-navy dark:text-white" />
      <Card className="w-full max-w-sm">
        <CardHeader>
          <CardTitle>Create your account</CardTitle>
          <CardDescription>You are the owner of this Machiot. You sign in with this email and password.</CardDescription>
        </CardHeader>
        <CardContent>
          <form onSubmit={submit} className="grid gap-4">
            <Field id="email" label="Email" type="email" autoComplete="username" autoFocus />
            <Field id="password" label="Password (12 characters or more)" type="password" autoComplete="new-password" minLength={12} />
            <Field id="confirm" label="Password again" type="password" autoComplete="new-password" minLength={12} />
            {error && (
              <Alert variant="error">
                <AlertDescription>{error}</AlertDescription>
              </Alert>
            )}
            <Button type="submit" disabled={busy}>Create account</Button>
          </form>
        </CardContent>
      </Card>
    </main>
  )
}
