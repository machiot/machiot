import { useEffect, useSyncExternalStore } from 'react'

// The devices a mounted page wants bulky events (telemetry, stats) for, besides the device route's own.
let followed: readonly string[] = []
const subs = new Set<() => void>()

function set(ids: readonly string[]) {
  followed = ids
  subs.forEach((f) => f())
}

/** useFollowed is the current list, for useLive. */
export const useFollowed = () =>
  useSyncExternalStore(
    (cb) => (subs.add(cb), () => subs.delete(cb)),
    () => followed,
  )

/** useFollow asks the live socket to stream these devices' telemetry while the caller is mounted. */
export function useFollow(ids: string[]): void {
  const key = [...new Set(ids)].sort().join(',')
  useEffect(() => {
    const mine = key ? key.split(',') : []
    set(mine)
    // ponytail: last caller wins; clear only our own list, so another mounted follower keeps its stream.
    return () => { if (followed === mine) set([]) }
  }, [key])
}
