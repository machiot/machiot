import { createRoute, redirect } from '@tanstack/react-router'
import { loginRoute } from '@/features/auth/routes'
import { deviceIndexRoute, deviceRoute, devicesRoute } from '@/features/devices/routes'
import { pinsRoute } from '@/features/pins/routes'
import { i2cRoute } from '@/features/i2c/routes'
import { loopRoute } from '@/features/loop/routes'
import { firmwareTabRoute } from '@/features/deploys/routes'
import { chartsRoute } from '@/features/charts/routes'
import { healthRoute, movedRoutes } from '@/features/health/routes'
import { commandsRoute } from '@/features/commands/routes'
import { addDeviceRoute } from '@/features/provisioning/routes'
import { firmwareRoute, otaRoute, rolloutRoute } from '@/features/ota/routes'
import { tokensRoute, usersRoute } from '@/features/users/routes'
import { securityRoute, settingsRoute } from '@/features/settings/routes'
import { panelRoute, publicPanelRoute } from '@/features/panels/routes'
import { extensionRoutes } from '@/extensions'
import { authedRoute, rootRoute } from './root'

const indexRoute = createRoute({
  getParentRoute: () => authedRoute,
  path: '/',
  beforeLoad: () => {
    throw redirect({ to: '/devices' })
  },
})

const authedChildren = [
  indexRoute,
  devicesRoute,
  addDeviceRoute,
  otaRoute,
  firmwareRoute,
  rolloutRoute,
  usersRoute,
  tokensRoute,
  settingsRoute,
  securityRoute,
  panelRoute,
  deviceRoute.addChildren([deviceIndexRoute, pinsRoute, i2cRoute, loopRoute, firmwareTabRoute, healthRoute, chartsRoute, commandsRoute, ...movedRoutes]),
]

export const routeTree = rootRoute.addChildren([loginRoute, publicPanelRoute, authedRoute.addChildren(authedChildren)])

export function buildRouteTree(): typeof routeTree {
  const extra = extensionRoutes()
  if (extra.length === 0) return routeTree
  // ponytail: extension routes are not in the generated route types, so typed <Link to> cannot
  authedRoute.addChildren([...authedChildren, ...extra] as typeof authedChildren)
  return routeTree
}
