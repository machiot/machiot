import { createRoute } from '@tanstack/react-router'
import { busQuery, i2cDevicesQuery } from '@/api/i2c'
import { loaderOrgId } from '@/app/session'
import { deviceRoute } from '@/features/devices/routes'
import { I2cPage } from './I2cPage'

export const i2cRoute = createRoute({
  getParentRoute: () => deviceRoute,
  path: 'i2c',
  loader: async ({ context: { queryClient }, params }) => {
    const orgId = await loaderOrgId(queryClient)
    await Promise.all([
      queryClient.ensureQueryData(busQuery(orgId, params.id)),
      queryClient.ensureQueryData(i2cDevicesQuery(orgId, params.id)),
    ])
  },
  component: function I2cRoute() {
    return <I2cPage id={i2cRoute.useParams().id} />
  },
})
