import { queryOptions } from '@tanstack/react-query'
import { api } from './client'
import type { paths } from './schema'

export type Task = paths['/api/v1/desktop/status']['get']['responses']['200']['content']['application/json']['tasks'][number]

/** desktopTasks are desktop mode's running downloads and installs; empty elsewhere (the endpoint is 404). */
export const desktopTasksQuery = (refetchInterval: number | false) =>
  queryOptions({
    queryKey: ['desktop', 'status'],
    queryFn: async (): Promise<Task[]> => {
      const res = await api.GET('/api/v1/desktop/status')
      return res.data?.tasks ?? []
    },
    refetchInterval,
    retry: false,
  })

/** ownerSetupNeeded is true while no account exists yet, on this computer's own dashboard address. */
export const ownerSetupQuery = queryOptions({
  queryKey: ['setup', 'owner'],
  queryFn: async (): Promise<boolean> => (await api.GET('/api/v1/setup/owner')).data?.needed ?? false,
  retry: false,
})

const mb = (n: number) => `${(n / 1048576).toFixed(1)} MB`

/** taskDetail is "12.0 of 30.0 MB" for downloads; percent-only tasks (max 100) show nothing extra. */
export const taskDetail = (t: Task) => (t.total > 100 ? `${mb(t.done)} of ${mb(t.total)}` : undefined)
