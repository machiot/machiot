import { queryOptions } from '@tanstack/react-query'
import { api } from './client'
import type { paths } from './schema'

export type Task = paths['/api/v1/desktop/status']['get']['responses']['200']['content']['application/json']['tasks'][number]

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

export const ownerSetupQuery = queryOptions({
  queryKey: ['setup', 'owner'],
  queryFn: async (): Promise<boolean> => (await api.GET('/api/v1/setup/owner')).data?.needed ?? false,
  retry: false,
})

const mb = (n: number) => `${(n / 1048576).toFixed(1)} MB`

export const taskDetail = (t: Task) => (t.total > 100 ? `${mb(t.done)} of ${mb(t.total)}` : undefined)
