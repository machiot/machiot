import { useQuery } from '@tanstack/react-query'
import { createRoute, redirect, useRouter } from '@tanstack/react-router'
import { meKey, meQuery } from '@/api/auth'
import { ownerSetupQuery } from '@/api/desktop'
import { rootRoute } from '@/app/root'
import { CreateOwnerPage, LoginPage } from './LoginPage'

export const loginRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/login',
  // Only same-origin paths: "//host", "/\host" and control characters would leave the site.
  validateSearch: (s: Record<string, unknown>): { redirect?: string } =>
    typeof s.redirect === 'string' && /^\/(?![/\\])[^\t\n\r]*$/.test(s.redirect) ? { redirect: s.redirect } : { redirect: undefined },
  beforeLoad: async ({ context: { queryClient }, search }) => {
    // Fresh loads only: in-app trips here (401, logout, 1008) still hold the ended session in the cache.
    if (queryClient.getQueryState(meKey)) return
    if (await queryClient.ensureQueryData(meQuery).catch(() => null)) throw redirect({ href: search.redirect ?? '/devices' })
  },
  component: LoginRoute,
})

function LoginRoute() {
  const { redirect } = loginRoute.useSearch()
  const router = useRouter()
  const { data: firstStart } = useQuery(ownerSetupQuery)
  const done = () => router.history.push(redirect ?? '/devices')
  return firstStart ? <CreateOwnerPage onSignedIn={done} /> : <LoginPage onSignedIn={done} />
}
