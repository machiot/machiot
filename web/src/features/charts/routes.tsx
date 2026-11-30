import { createRoute } from '@tanstack/react-router'
import { deviceRoute } from '@/features/devices/routes'
import { ChartsPage } from './ChartsPage'

export const chartsRoute = createRoute({
  getParentRoute: () => deviceRoute,
  path: 'charts',
  component: function ChartsRoute() {
    return <ChartsPage id={chartsRoute.useParams().id} />
  },
})
