import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { panelQuery } from '@/api/panels'
import { ApiError } from '@/api/client'
import { Empty, EmptyHeader, EmptyTitle } from '@/components/ui/empty'
import { hasRole, useOrgId, useSession } from '@/app/session'
import { useFollow } from '@/live/follow'
import { PanelGrid } from './PanelGrid'

/** PanelPage shows one panel; `edit` is the route's ?edit=1, used by edit mode (Task 11). */
export function PanelPage({ id }: { id: string; edit?: boolean }) {
  const orgId = useOrgId()
  const session = useSession()
  const q = useQuery(panelQuery(orgId, id))
  useFollow(q.data ? [...new Set(q.data.doc.widgets.flatMap((w) => w.targets.filter((t) => t.telemetry).map((t) => t.device)))] : [])

  if (q.error instanceof ApiError && q.error.status === 404)
    return (
      <Empty>
        <EmptyHeader>
          <EmptyTitle>This panel was deleted</EmptyTitle>
        </EmptyHeader>
        <Link to="/devices">Go to Devices</Link>
      </Empty>
    )
  if (!q.data) return null
  const p = q.data
  return (
    <div className="space-y-4">
      <header className="flex items-center justify-between gap-2">
        <h1 className="text-xl font-semibold">{p.name}</h1>
        {/* Task 11 adds Edit here, for canEdit */}
      </header>
      {p.doc.widgets.length === 0 ? (
        <Empty>
          <EmptyHeader>
            <EmptyTitle>{hasRole(session, 'operator') ? 'No widgets yet' : 'Nothing here yet'}</EmptyTitle>
          </EmptyHeader>
        </Empty>
      ) : (
        <PanelGrid items={p.doc.widgets} editing={false} />
      )}
    </div>
  )
}
