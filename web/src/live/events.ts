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

/** LiveEvent is one message of GET /api/v1/live (docs/server/api.md, "Live events"). */
export type LiveEvent = { type: string; device_id: string; data?: unknown }

/** applyEvent maps one live event onto the query cache. */
export function applyEvent(qc: QueryClient, orgId: string, e: LiveEvent): void {
  switch (e.type) {
    case 'presence': {
      const { online } = e.data as { online: boolean }
      // Going online or offline is the device last seen; keeps an offline row's "last seen" right.
      const last_seen = new Date().toISOString()
      const list = qc.getQueryData<Device[]>(devicesKey(orgId))
      if (list && !list.some((d) => d.id === e.device_id)) {
        // A device we have not listed yet, for example one just added. No
        // setQueryData on this key afterwards: it would clear isInvalidated.
        void qc.invalidateQueries({ queryKey: devicesKey(orgId), exact: true })
      } else {
        // An updater that returns undefined leaves an empty cache entry alone.
        qc.setQueryData<Device[]>(devicesKey(orgId), (l) => l?.map((d) => (d.id === e.device_id ? { ...d, online, last_seen } : d)))
      }
      qc.setQueryData<Device>(deviceKey(orgId, e.device_id), (d) => d && { ...d, online, last_seen })
      return
    }
    case 'pins':
      // No payload: the device reported state, or a pin command changed.
      void qc.invalidateQueries({ queryKey: pinsKey(orgId, e.device_id) })
      return
    case 'command': {
      // Written even when nobody watches it yet: the event can beat the POST reply.
      // An unwatched entry is garbage-collected after gcTime.
      const s = e.data as { id: string; status: CommandStatus['status']; reason?: string }
      qc.setQueryData<CommandStatus>(commandKey(orgId, e.device_id, s.id), { id: s.id, status: s.status, reason: s.reason ?? '' })
      // exact: refetch the list only, not every cached single command under it.
      void qc.invalidateQueries({ queryKey: commandsKey(orgId, e.device_id), exact: true })
      return
    }
    case 'telemetry':
    case 'stats': {
      // Bulky: only a socket that follows this device gets them (6a, 6b).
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
      // Every subscriber gets it: hello.loop, a fault, or a loop.run/stop ack (docs/loop.md).
      // A param change sends no state: only refetch.
      const s = e.data as { id?: string; state: Loop['reported_state']; r?: string } | undefined | null
      if (s) {
        qc.setQueryData<Loop | null>(
          loopKey(orgId, e.device_id),
          (l) => l && { ...l, ...(s.id ? { reported_id: s.id } : {}), reported_state: s.state, reported_r: s.r },
        )
      }
      // The desired run is not in this event (another operator's stop sends none): refetch it. The patch above keeps the status live meanwhile.
      void qc.invalidateQueries({ queryKey: loopKey(orgId, e.device_id), exact: true })
      return
    }
    case 'deploy': {
      // Sent on a stage change only; the deploy is refetched for its log. Done means a new image with
      // new caps and a new firmware_id on the loop: deviceKey prefixes the loop and deploy keys.
      const { stage } = e.data as Pick<Deploy, 'stage'>
      void qc.invalidateQueries({ queryKey: stage === 'done' ? deviceKey(orgId, e.device_id) : deployKey(orgId, e.device_id) })
      return
    }
    case 'device':
      // Renamed: refetch the list and that device, not the pins and telemetry under the same prefix.
      void qc.invalidateQueries({ queryKey: devicesKey(orgId), exact: true })
      void qc.invalidateQueries({ queryKey: deviceKey(orgId, e.device_id), exact: true })
      return
    case 'panel':
      // The list and every open panel: an editor keeps its draft in state, so a refetch never drops edits.
      void qc.invalidateQueries({ queryKey: panelsKey(orgId) })
      return
    case 'alert':
      // Raised or acknowledged; the list is small, so refetch it.
      void qc.invalidateQueries({ queryKey: alertsKey(orgId, e.device_id) })
      return
    case 'ota': {
      // One device's job changed (6d); every subscriber gets it.
      const job = e.data as OtaJob
      const key = jobsKey(orgId, job.rollout_id)
      const jobs = qc.getQueryData<OtaJob[]>(key)
      if (jobs?.some((j) => j.id === job.id)) {
        qc.setQueryData<OtaJob[]>(key, jobs.map((j) => (j.id === job.id ? job : j)))
      } else {
        void qc.invalidateQueries({ queryKey: key, exact: true })
      }
      // Counts and status live on the rollout; there is no rollout-level event.
      // ponytail: two refetches per job event; Query dedups in-flight ones. Batch them if large rollouts feel slow.
      void qc.invalidateQueries({ queryKey: rolloutKey(orgId, job.rollout_id), exact: true })
      void qc.invalidateQueries({ queryKey: rolloutsKey(orgId), exact: true })
      if (job.status === 'succeeded') {
        // The device's hello already stored the new fw_version.
        void qc.invalidateQueries({ queryKey: deviceKey(orgId, job.device_id), exact: true })
        void qc.invalidateQueries({ queryKey: devicesKey(orgId), exact: true })
      }
      return
    }
  }
}
