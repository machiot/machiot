import { createRoute } from '@tanstack/react-router'
import { pinsQuery } from '@/api/pins'
import { loaderOrgId } from '@/app/session'
import { deviceRoute } from '@/features/devices/routes'
import { PinsPage } from './PinsPage'

export const pinsRoute = createRoute({
  getParentRoute: () => deviceRoute,
  path: 'pins',
  loader: async ({ context: { queryClient }, params }) => {
    const orgId = await loaderOrgId(queryClient)
    return queryClient.ensureQueryData(pinsQuery(orgId, params.id))
  },
  component: function PinsRoute() {
    return <PinsPage id={pinsRoute.useParams().id} />
  },
})
