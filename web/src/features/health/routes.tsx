import { createRoute, redirect } from '@tanstack/react-router'
import { telemetryKeysQuery } from '@/api/telemetry'
import { loaderOrgId } from '@/app/session'
import { deviceRoute } from '@/features/devices/routes'
import { HealthPage } from './HealthPage'

export const healthRoute = createRoute({
  getParentRoute: () => deviceRoute,
  path: 'health',
  loader: async ({ context: { queryClient }, params }) =>
    queryClient.ensureQueryData(telemetryKeysQuery(await loaderOrgId(queryClient), params.id)),
  component: function HealthRoute() {
    return <HealthPage id={healthRoute.useParams().id} />
  },
})

// Health replaced the Events and Task Manager tabs; old links land on it.
const moved = (path: string) =>
  createRoute({
    getParentRoute: () => deviceRoute,
    path,
    beforeLoad: ({ params }) => {
      throw redirect({ to: '/devices/$id/health', params })
    },
  })
export const movedRoutes = [moved('telemetry'), moved('tasks')]
