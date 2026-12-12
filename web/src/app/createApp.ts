import { MutationCache, QueryCache, QueryClient } from '@tanstack/react-query'
import { createRouter, type RouterHistory } from '@tanstack/react-router'
import { ApiError } from '@/api/client'
import { buildRouteTree } from './router'

export function createApp(history?: RouterHistory) {
  const on401 = (err: unknown) => {
    if (!(err instanceof ApiError) || err.status !== 401 || err.code === 'invalid_credentials') return
    const { pathname, href } = router.state.location
    if (pathname === '/login' || pathname.startsWith('/p/')) return
    void router.navigate({ to: '/login', search: { redirect: href } }).then(() => queryClient.clear())
  }
  const queryClient = new QueryClient({
    queryCache: new QueryCache({ onError: on401 }),
    mutationCache: new MutationCache({ onError: on401 }),
    defaultOptions: {
      queries: {
        staleTime: 30_000,
        retry: (n, err) => !(err instanceof ApiError && err.status < 500) && n < 2,
      },
    },
  })
  const router = createRouter({ routeTree: buildRouteTree(), context: { queryClient }, history, defaultPreload: 'intent', defaultPreloadStaleTime: 0 })
  return { queryClient, router }
}

export type AppRouter = ReturnType<typeof createApp>['router']

declare module '@tanstack/react-router' {
  interface Register {
    router: AppRouter
  }
}
