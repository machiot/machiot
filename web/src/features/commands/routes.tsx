import { createRoute } from '@tanstack/react-router'
import { commandsQuery } from '@/api/commands'
import { loaderOrgId } from '@/app/session'
import { deviceRoute } from '@/features/devices/routes'
import { CommandsPage } from './CommandsPage'

export const commandsRoute = createRoute({
  getParentRoute: () => deviceRoute,
  path: 'commands',
  loader: async ({ context: { queryClient }, params }) =>
    queryClient.ensureQueryData(commandsQuery(await loaderOrgId(queryClient), params.id)),
  component: function CommandsRoute() {
    return <CommandsPage id={commandsRoute.useParams().id} />
  },
})
