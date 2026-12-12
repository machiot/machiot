import type { QueryClient } from '@tanstack/react-query'
import { commandKey, commandsKey, type CommandStatus } from '@/api/commands'
import { deviceKey, devicesKey, type Device } from '@/api/devices'
import { deployKey, type Deploy } from '@/api/deploys'
import { loopKey, type Loop } from '@/api/loop'
import { pinsKey } from '@/api/pins'
import { panelsKey } from '@/api/panels'
import { jobsKey, rolloutKey, rolloutsKey, type OtaJob } from '@/api/ota'
import { alertsKey } from '@/api/alerts'
import { appendLive, telemetryKeysKey, telemetryPrefix, type Series } from '@/api/telemetry'

export type LiveEvent = { type: string; device_id: string; data?: unknown }

export function applyEvent(qc: QueryClient, orgId: string, e: LiveEvent): void {
  switch (e.type) {
    case 'presence': {
      const { online } = e.data as { online: boolean }
      const last_seen = new Date().toISOString()
      const list = qc.getQueryData<Device[]>(devicesKey(orgId))
      if (list && !list.some((d) => d.id === e.device_id)) {
        void qc.invalidateQueries({ queryKey: devicesKey(orgId), exact: true })
      } else {
        qc.setQueryData<Device[]>(devicesKey(orgId), (l) => l?.map((d) => (d.id === e.device_id ? { ...d, online, last_seen } : d)))
      }
      qc.setQueryData<Device>(deviceKey(orgId, e.device_id), (d) => d && { ...d, online, last_seen })
      return
    }
    case 'pins':
      void qc.invalidateQueries({ queryKey: pinsKey(orgId, e.device_id) })
      return
    case 'command': {
      const s = e.data as { id: string; status: CommandStatus['status']; reason?: string }
      qc.setQueryData<CommandStatus>(commandKey(orgId, e.device_id, s.id), { id: s.id, status: s.status, reason: s.reason ?? '' })
      void qc.invalidateQueries({ queryKey: commandsKey(orgId, e.device_id), exact: true })
      return
    }
    case 'telemetry':
    case 'stats': {
      const { ts, values } = e.data as { ts: number; values: Record<string, number> }
      for (const [key] of qc.getQueriesData<Series[]>({ queryKey: telemetryPrefix(orgId, e.device_id) })) {
        qc.setQueryData<Series[]>(key, (s) => appendLive(s, ts, values, key[4] as number))
      }
      const known = qc.getQueryData<string[]>(telemetryKeysKey(orgId, e.device_id))
      if (known && Object.keys(values).some((k) => !known.includes(k))) {
        void qc.invalidateQueries({ queryKey: telemetryKeysKey(orgId, e.device_id) })
      }
      return
    }
    case 'loop': {
      const s = e.data as { id?: string; state: Loop['reported_state']; r?: string } | undefined | null
      if (s) {
        qc.setQueryData<Loop | null>(
          loopKey(orgId, e.device_id),
          (l) => l && { ...l, ...(s.id ? { reported_id: s.id } : {}), reported_state: s.state, reported_r: s.r },
        )
      }
      void qc.invalidateQueries({ queryKey: loopKey(orgId, e.device_id), exact: true })
      return
    }
    case 'deploy': {
      const { stage } = e.data as Pick<Deploy, 'stage'>
      void qc.invalidateQueries({ queryKey: stage === 'done' ? deviceKey(orgId, e.device_id) : deployKey(orgId, e.device_id) })
      return
    }
    case 'device':
      void qc.invalidateQueries({ queryKey: devicesKey(orgId), exact: true })
      void qc.invalidateQueries({ queryKey: deviceKey(orgId, e.device_id), exact: true })
      return
    case 'panel':
      void qc.invalidateQueries({ queryKey: panelsKey(orgId) })
      return
    case 'alert':
      void qc.invalidateQueries({ queryKey: alertsKey(orgId, e.device_id) })
      return
    case 'ota': {
      const job = e.data as OtaJob
      const key = jobsKey(orgId, job.rollout_id)
      const jobs = qc.getQueryData<OtaJob[]>(key)
      if (jobs?.some((j) => j.id === job.id)) {
        qc.setQueryData<OtaJob[]>(key, jobs.map((j) => (j.id === job.id ? job : j)))
      } else {
        void qc.invalidateQueries({ queryKey: key, exact: true })
      }
      // ponytail: two refetches per job event; Query dedups in-flight ones. Batch them if large rollouts feel slow.
      void qc.invalidateQueries({ queryKey: rolloutKey(orgId, job.rollout_id), exact: true })
      void qc.invalidateQueries({ queryKey: rolloutsKey(orgId), exact: true })
      if (job.status === 'succeeded') {
        void qc.invalidateQueries({ queryKey: deviceKey(orgId, job.device_id), exact: true })
        void qc.invalidateQueries({ queryKey: devicesKey(orgId), exact: true })
      }
      return
    }
  }
}
