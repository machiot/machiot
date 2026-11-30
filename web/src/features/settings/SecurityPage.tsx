import { useSuspenseInfiniteQuery, useSuspenseQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { ScrollText } from 'lucide-react'
import { eventLabel, securityQuery, type SecurityEvent } from '@/api/audit'
import { usersQuery } from '@/api/users'
import { hasRole, useOrgId, useSession } from '@/app/session'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { Empty, EmptyHeader, EmptyMedia, EmptyTitle } from '@/components/ui/empty'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { When } from '@/lib/format'

export function SecurityPage() {
  if (!hasRole(useSession(), 'admin')) {
    return (
      <Alert variant="warning">
        <AlertDescription>Only admins can see the security log.</AlertDescription>
      </Alert>
    )
  }
  return <SecurityLog />
}

function SecurityLog() {
  const orgId = useOrgId()
  const { data, hasNextPage, fetchNextPage, isFetchingNextPage } = useSuspenseInfiniteQuery(securityQuery(orgId))
  const { data: users } = useSuspenseQuery(usersQuery(orgId))
  // A deleted user shows as their ID.
  const email = new Map(users.map((u) => [u.id, u.email]))
  const who = (id?: string) => (id ? (email.get(id) ?? id) : '')
  const events = data.pages.flatMap((p) => p.events)

  return (
    <div className="space-y-4">
      <div>
        <h1 className="font-semibold text-2xl">Security log</h1>
        <p className="text-muted-foreground text-sm">
          Sign-ins, 2FA, tokens, users, devices and OTA, newest first. Nobody can edit or delete entries.
        </p>
      </div>
      {events.length === 0 ? (
        <Empty className="rounded-xl border border-dashed">
          <EmptyHeader>
            <EmptyMedia variant="icon"><ScrollText /></EmptyMedia>
            <EmptyTitle>No events yet.</EmptyTitle>
          </EmptyHeader>
        </Empty>
      ) : (
        <Card className="overflow-hidden py-0">
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>When</TableHead>
                <TableHead>Event</TableHead>
                <TableHead>By</TableHead>
                <TableHead>Subject</TableHead>
                <TableHead>IP</TableHead>
                <TableHead>Detail</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {events.map((e) => (
                <TableRow key={e.id}>
                  <TableCell className="whitespace-nowrap"><When at={e.created_at} /></TableCell>
                  <TableCell>{eventLabel(e.kind)}</TableCell>
                  <TableCell>{who(e.actor_id)}</TableCell>
                  <TableCell>
                    <Subject e={e} text={who(e.subject_id)} />
                  </TableCell>
                  <TableCell>{e.ip}</TableCell>
                  <TableCell>{e.detail}</TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </Card>
      )}
      {hasNextPage && (
        <Button variant="outline" onClick={() => void fetchNextPage()} disabled={isFetchingNextPage}>
          Older events
        </Button>
      )}
    </div>
  )
}

/** Subject links rollouts, images and devices to their pages; users show their email. */
function Subject({ e, text }: { e: SecurityEvent; text: string }) {
  const id = e.subject_id
  if (!id) return null
  const link = 'underline'
  if (e.kind.startsWith('ota_rollout_'))
    return <Link to="/ota/rollouts/$id" params={{ id }} className={link}>{text}</Link>
  if (e.kind === 'firmware_uploaded')
    return <Link to="/ota/firmware/$id" params={{ id }} className={link}>{text}</Link>
  if (e.kind.startsWith('device_'))
    return <Link to="/devices/$id" params={{ id }} className={link}>{text}</Link>
  return <>{text}</>
}
