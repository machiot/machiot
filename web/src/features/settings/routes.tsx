import { createRoute } from '@tanstack/react-router'
import { meQuery } from '@/api/auth'
import { securityQuery } from '@/api/audit'
import { usersQuery } from '@/api/users'
import { authedRoute } from '@/app/root'
import { hasRole } from '@/app/session'
import { SecurityPage } from './SecurityPage'
import { SettingsPage } from './SettingsPage'

// No loader: the page needs only the session, which the guard has loaded.
export const settingsRoute = createRoute({
  getParentRoute: () => authedRoute,
  path: '/settings',
  component: SettingsPage,
})

export const securityRoute = createRoute({
  getParentRoute: () => authedRoute,
  path: '/security',
  loader: async ({ context: { queryClient } }) => {
    const s = (await queryClient.ensureQueryData(meQuery))!
    // Non-admins get a 403 here; the page tells them instead.
    if (!hasRole(s, 'admin')) return
    const orgId = s.user.org_id
    await Promise.all([
      queryClient.prefetchInfiniteQuery(securityQuery(orgId)),
      queryClient.ensureQueryData(usersQuery(orgId)),
    ])
  },
  component: SecurityPage,
})
