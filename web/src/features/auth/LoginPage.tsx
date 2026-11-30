import { type ComponentProps, type FormEvent, useState } from 'react'
import { useLogin } from '@/api/auth'
import { ApiError } from '@/api/client'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'

const messages: Record<string, string> = {
  invalid_credentials: 'Wrong email, password or code.',
  rate_limited: 'Too many attempts. Wait a minute and try again.',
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
    <main className="flex min-h-svh items-center justify-center bg-muted p-4">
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
