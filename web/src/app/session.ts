import type { QueryClient } from '@tanstack/react-query'
import { meQuery, type Role, type Session } from '@/api/auth'
import { useQuery } from '@tanstack/react-query'

const rank: Record<Role, number> = { viewer: 0, operator: 1, admin: 2, owner: 3 }

export function useSession(): Session {
  const { data } = useQuery(meQuery)
  if (!data) throw new Error('useSession used outside the signed-in layout')
  return data
}

export function useOrgId(): string {
  return useSession().user.org_id
}

export async function loaderOrgId(qc: QueryClient): Promise<string> {
  return (await qc.ensureQueryData(meQuery))!.user.org_id
}

export function hasRole(s: Session, min: Role): boolean {
  return rank[s.user.role] >= rank[min]
}
