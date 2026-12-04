import { createRoute, type ErrorComponentProps } from '@tanstack/react-router'
import { ApiError } from '@/api/client'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { devicesQuery } from '@/api/devices'
import { firmwareQuery, jobsQuery, rolloutQuery, rolloutsQuery } from '@/api/ota'
import { authedRoute } from '@/app/root'
import { loaderOrgId } from '@/app/session'
import { FirmwarePage } from './FirmwarePage'
import { OtaPage } from './OtaPage'
import { RolloutPage } from './RolloutPage'

function Missing(what: string) {
  return function OtaError({ error }: ErrorComponentProps) {
    const gone = error instanceof ApiError && error.status === 404
    return (
      <Alert variant="error">
        <AlertDescription>{gone ? `No such ${what}` : error.message}</AlertDescription>
      </Alert>
    )
  }
}

export const rolloutRoute = createRoute({
  getParentRoute: () => authedRoute,
  path: '/ota/rollouts/$id',
  loader: async ({ context: { queryClient }, params }) => {
    const orgId = await loaderOrgId(queryClient)
    await Promise.all([
      queryClient.ensureQueryData(rolloutQuery(orgId, params.id)),
      queryClient.ensureQueryData(jobsQuery(orgId, params.id)),
    ])
  },
  errorComponent: Missing('rollout'),
  component: function RolloutRoute() {
    return <RolloutPage id={rolloutRoute.useParams().id} />
  },
})

export const firmwareRoute = createRoute({
  getParentRoute: () => authedRoute,
  path: '/ota/firmware/$id',
  loader: async ({ context: { queryClient } }) => {
    const orgId = await loaderOrgId(queryClient)
    await Promise.all([queryClient.ensureQueryData(firmwareQuery(orgId)), queryClient.ensureQueryData(devicesQuery(orgId))])
  },
  errorComponent: Missing('image'),
  component: function FirmwareRoute() {
    return <FirmwarePage id={firmwareRoute.useParams().id} />
  },
})

export const otaRoute = createRoute({
  getParentRoute: () => authedRoute,
  path: '/ota',
  loader: async ({ context: { queryClient } }) => {
    const orgId = await loaderOrgId(queryClient)
    await Promise.all([queryClient.ensureQueryData(firmwareQuery(orgId)), queryClient.ensureQueryData(rolloutsQuery(orgId))])
  },
  component: OtaPage,
})
