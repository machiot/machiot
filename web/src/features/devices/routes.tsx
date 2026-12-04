import { createRoute, redirect, type ErrorComponentProps } from '@tanstack/react-router'
import { ApiError } from '@/api/client'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { deviceQuery, devicesQuery } from '@/api/devices'
import { loaderOrgId } from '@/app/session'
import { authedRoute } from '@/app/root'
import { DeviceLayout } from './DeviceLayout'
import { FleetPage } from './FleetPage'

export const devicesRoute = createRoute({
  getParentRoute: () => authedRoute,
  path: '/devices',
  loader: async ({ context: { queryClient } }) =>
    queryClient.ensureQueryData(devicesQuery(await loaderOrgId(queryClient))),
  component: FleetPage,
})

export const deviceRoute = createRoute({
  getParentRoute: () => authedRoute,
  path: '/devices/$id',
  loader: async ({ context: { queryClient }, params }) =>
    queryClient.ensureQueryData(deviceQuery(await loaderOrgId(queryClient), params.id)),
  errorComponent: DeviceError,
  component: function DeviceRoute() {
    return <DeviceLayout id={deviceRoute.useParams().id} />
  },
})

export const deviceIndexRoute = createRoute({
  getParentRoute: () => deviceRoute,
  path: '/',
  beforeLoad: ({ params }) => {
    throw redirect({ to: '/devices/$id/pins', params })
  },
})

function DeviceError({ error }: ErrorComponentProps) {
  const gone = error instanceof ApiError && error.status === 404
  return (
    <Alert variant="error">
      <AlertDescription>{gone ? 'No such device' : error.message}</AlertDescription>
    </Alert>
  )
}
