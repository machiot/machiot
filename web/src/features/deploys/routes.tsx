import { createRoute } from '@tanstack/react-router'
import { deployQuery } from '@/api/deploys'
import { loopQuery } from '@/api/loop'
import { loaderOrgId } from '@/app/session'
import { deviceRoute } from '@/features/devices/routes'
import { FirmwarePage } from './FirmwarePage'

export const firmwareTabRoute = createRoute({
  getParentRoute: () => deviceRoute,
  path: 'firmware',
  loader: async ({ context: { queryClient }, params }) => {
    const orgId = await loaderOrgId(queryClient)
    await Promise.all([queryClient.ensureQueryData(deployQuery(orgId, params.id)), queryClient.ensureQueryData(loopQuery(orgId, params.id))])
  },
  component: function FirmwareTabRoute() {
    return <FirmwarePage id={firmwareTabRoute.useParams().id} />
  },
})
