import type { QueryClient } from '@tanstack/react-query'
import { createRootRouteWithContext, createRoute, Outlet, redirect } from '@tanstack/react-router'
import { meQuery } from '@/api/auth'
import { AppShell } from './AppShell'

export const rootRoute = createRootRouteWithContext<{ queryClient: QueryClient }>()({
  component: Outlet,
  notFoundComponent: () => <p className="p-4">Page not found.</p>,
})

/** authedRoute is the signed-in layout; feature routes use it as parent. */
export const authedRoute = createRoute({
  getParentRoute: () => rootRoute,
  id: 'authed',
  beforeLoad: async ({ context, location }) => {
    const session = await context.queryClient.ensureQueryData(meQuery)
    if (!session) throw redirect({ to: '/login', search: { redirect: location.href } })
    // auth.require_2fa (4b): every other /api/v1 route answers 403 totp_setup_required until 2FA is on.
    if (session.totp_setup_required && location.pathname !== '/settings') throw redirect({ to: '/settings' })
  },
  component: AppShell,
})
