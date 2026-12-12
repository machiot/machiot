import { useQueryClient } from '@tanstack/react-query'
import { useEffect, useState } from 'react'
import { publicLiveURL, publicPanelKey } from '@/api/publicPanels'

export type LiveValue = { v: number | null; online: boolean }
export type LiveValues = Record<string, LiveValue>

export function usePublicLive(token: string, enabled: boolean): { values: LiveValues; reconnect: () => void } {
  const qc = useQueryClient()
  const [values, setValues] = useState<LiveValues>({})
  const [gen, setGen] = useState(0)
  useEffect(() => {
    if (!enabled) return
    let ws: WebSocket | undefined
    let retry: ReturnType<typeof setTimeout> | undefined
    let stopped = false
    let delay = 2000
    const connect = () => {
      ws = new WebSocket(publicLiveURL(token))
      ws.onmessage = (e) => {
        delay = 2000
        try {
          const f = JSON.parse(e.data as string) as { values: LiveValues }
          setValues((prev) => ({ ...prev, ...f.values }))
        } catch {
        }
      }
      ws.onclose = (e) => {
        if (stopped) return
        const again = () => {
          if (stopped) return
          retry = setTimeout(connect, delay)
          delay = Math.min(delay * 2, 60_000)
        }
        if (e.code === 1008) void qc.invalidateQueries({ queryKey: publicPanelKey(token) }).then(again)
        else again()
      }
    }
    connect()
    return () => {
      stopped = true
      clearTimeout(retry)
      ws?.close()
    }
  }, [token, enabled, gen, qc])
  return { values, reconnect: () => setGen((g) => g + 1) }
}
