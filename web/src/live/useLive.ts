import { useQueryClient } from '@tanstack/react-query'
import { useRouter, useRouterState } from '@tanstack/react-router'
import { useEffect } from 'react'
import { meQuery } from '@/api/auth'
import { devicesKey } from '@/api/devices'
import { otaKey } from '@/api/ota'
import { useOrgId } from '@/app/session'
import { applyEvent, type LiveEvent } from './events'
import { useFollowed } from './follow'

/** liveURL is the live endpoint on this origin; each device's telemetry and stats are streamed too (max 32). */
export const liveURL = (devices: readonly string[] = []) => {
  const q = new URLSearchParams(devices.slice(0, 32).map((d) => ['device', d]))
  return `${location.protocol === 'https:' ? 'wss' : 'ws'}://${location.host}/api/v1/live${devices.length ? `?${q}` : ''}`
}

/** deviceOf is the device a dashboard path shows, if any. Device IDs are ULIDs, so none is "new". */
export function deviceOf(path: string): string | undefined {
  const id = /^\/devices\/([^/]+)/.exec(path)?.[1]
  return id === 'new' ? undefined : id
}

/** useLive keeps one live socket open for as long as the signed-in layout is mounted. */
export function useLive(): void {
  const qc = useQueryClient()
  const router = useRouter()
  const orgId = useOrgId()
  // Bulky events reach only a socket that follows a device (6a): follow the one on screen.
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
        // Events sent while no socket was open are lost: refetch what we show.
        void qc.invalidateQueries({ queryKey: devicesKey(orgId) })
        void qc.invalidateQueries({ queryKey: otaKey(orgId) })
      }
      ws.onmessage = (m) => applyEvent(qc, orgId, JSON.parse(m.data as string) as LiveEvent)
      ws.onclose = (e) => {
        if (stopped) return
        if (e.code !== 1008) return retry() // 1013 (fell behind), network drop, refused upgrade
        // 1008 is a dead session or a rate limit (docs/server/api.md, "Live events"): ask /auth/me which.
        qc.fetchQuery({ ...meQuery, staleTime: 0 }).then(
          (s) => {
            if (stopped) return
            if (s) return retry()
            void router.navigate({ to: '/login', search: { redirect: router.state.location.href } }).then(() => qc.clear())
          },
          // A 429 or a network error: the session may be fine, so keep trying.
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
