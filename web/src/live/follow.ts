import { useEffect, useSyncExternalStore } from 'react'

let followed: readonly string[] = []
const subs = new Set<() => void>()

function set(ids: readonly string[]) {
  followed = ids
  subs.forEach((f) => f())
}

export const useFollowed = () =>
  useSyncExternalStore(
    (cb) => (subs.add(cb), () => subs.delete(cb)),
    () => followed,
  )

export function useFollow(ids: string[]): void {
  const key = [...new Set(ids)].sort().join(',')
  useEffect(() => {
    const mine = key ? key.split(',') : []
    set(mine)
    // ponytail: last caller wins; clear only our own list, so another mounted follower keeps its stream.
    return () => { if (followed === mine) set([]) }
  }, [key])
}
