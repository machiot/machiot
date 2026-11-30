import { createRoute } from '@tanstack/react-router'
import { meQuery } from '@/api/auth'
import { tokensQuery, usersQuery } from '@/api/users'
import { authedRoute } from '@/app/root'
import { hasRole, loaderOrgId } from '@/app/session'
import { TokensPage } from './TokensPage'
import { UsersPage } from './UsersPage'

export const usersRoute = createRoute({
  getParentRoute: () => authedRoute,
  path: '/users',
  loader: async ({ context: { queryClient } }) => {
    const s = (await queryClient.ensureQueryData(meQuery))!
    // Non-admins get a 403 here; the page tells them instead.
    if (hasRole(s, 'admin')) await queryClient.ensureQueryData(usersQuery(s.user.org_id))
  },
  component: UsersPage,
})

// Every role may hold tokens; a token never does more than its user's role allows.
export const tokensRoute = createRoute({
  getParentRoute: () => authedRoute,
  path: '/tokens',
  loader: async ({ context: { queryClient } }) =>
    queryClient.ensureQueryData(tokensQuery(await loaderOrgId(queryClient))),
  component: TokensPage,
})
