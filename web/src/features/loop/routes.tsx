import { createRoute } from '@tanstack/react-router'
import { deployQuery } from '@/api/deploys'
import { loopQuery } from '@/api/loop'
import { loaderOrgId } from '@/app/session'
import { deviceRoute } from '@/features/devices/routes'
import { LoopPage } from './LoopPage'

export const loopRoute = createRoute({
  getParentRoute: () => deviceRoute,
  path: 'loop',
  loader: async ({ context: { queryClient }, params }) => {
    const orgId = await loaderOrgId(queryClient)
    await Promise.all([queryClient.ensureQueryData(loopQuery(orgId, params.id)), queryClient.ensureQueryData(deployQuery(orgId, params.id))])
  },
  component: function LoopRoute() {
    return <LoopPage id={loopRoute.useParams().id} />
  },
})
