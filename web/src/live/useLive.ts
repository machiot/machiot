import { useQueryClient } from '@tanstack/react-query'
import { useRouter, useRouterState } from '@tanstack/react-router'
import { useEffect } from 'react'
import { meQuery } from '@/api/auth'
import { devicesKey } from '@/api/devices'
import { otaKey } from '@/api/ota'
import { useOrgId } from '@/app/session'
import { applyEvent, type LiveEvent } from './events'
import { useFollowed } from './follow'

export const liveURL = (devices: readonly string[] = []) => {
  const q = new URLSearchParams(devices.slice(0, 32).map((d) => ['device', d]))
  return `${location.protocol === 'https:' ? 'wss' : 'ws'}://${location.host}/api/v1/live${devices.length ? `?${q}` : ''}`
}

export function deviceOf(path: string): string | undefined {
  const id = /^\/devices\/([^/]+)/.exec(path)?.[1]
  return id === 'new' ? undefined : id
}

export function useLive(): void {
  const qc = useQueryClient()
  const router = useRouter()
  const orgId = useOrgId()
  const device = useRouterState({ select: (s) => deviceOf(s.location.pathname) })
  const extra = useFollowed()
  // ponytail: a follow change reopens the socket, and the reopen refetches every ['devices', orgId] query.
  const follow = [...new Set([...(device ? [device] : []), ...extra])].sort().join(',')

  useEffect(() => {
    let ws: WebSocket | undefined
    let timer: ReturnType<typeof setTimeout> | undefined
    let tries = 0
    let stopped = false

    const retry = () => {
      timer = setTimeout(connect, Math.min(30_000, 500 * 2 ** tries++))
    }

    const connect = () => {
      ws = new WebSocket(liveURL(follow ? follow.split(',') : []))
      ws.onopen = () => {
        tries = 0
        void qc.invalidateQueries({ queryKey: devicesKey(orgId) })
        void qc.invalidateQueries({ queryKey: otaKey(orgId) })
      }
      ws.onmessage = (m) => applyEvent(qc, orgId, JSON.parse(m.data as string) as LiveEvent)
      ws.onclose = (e) => {
        if (stopped) return
        if (e.code !== 1008) return retry()
        qc.fetchQuery({ ...meQuery, staleTime: 0 }).then(
          (s) => {
            if (stopped) return
            if (s) return retry()
            void router.navigate({ to: '/login', search: { redirect: router.state.location.href } }).then(() => qc.clear())
          },
          () => {
            if (!stopped) retry()
          },
        )
      }
    }

    connect()
    return () => {
      stopped = true
      clearTimeout(timer)
      ws?.close()
    }
  }, [qc, router, orgId, follow])
}
