import { createRoute } from '@tanstack/react-router'
import { panelQuery } from '@/api/panels'
import { authedRoute, rootRoute } from '@/app/root'
import { loaderOrgId } from '@/app/session'
import { PanelPage } from './PanelPage'
import { PublicPanelPage } from './PublicPanelPage'

export const panelRoute = createRoute({
  getParentRoute: () => authedRoute,
  path: 'panels/$id',
  validateSearch: (s: Record<string, unknown>): { edit?: 1 } => (s.edit ? { edit: 1 } : {}),
  loader: async ({ context: { queryClient }, params }) => {
    const orgId = await loaderOrgId(queryClient)
    // A deleted panel renders its own message, so a 404 must not fail the route.
    await queryClient.prefetchQuery(panelQuery(orgId, params.id))
  },
  component: function PanelRoute() {
    return <PanelPage id={panelRoute.useParams().id} edit={!!panelRoute.useSearch().edit} />
  },
})

/** publicPanelRoute is outside the signed-in layout: a visitor needs no account. */
export const publicPanelRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: 'p/$token',
  component: function PublicPanelRoute() {
    return <PublicPanelPage token={publicPanelRoute.useParams().token} />
  },
})
