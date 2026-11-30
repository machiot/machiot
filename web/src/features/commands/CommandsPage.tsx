import { useSuspenseQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { commandsQuery, type Command } from '@/api/commands'
import { useOrgId } from '@/app/session'
import { Badge } from '@/components/ui/badge'
import { Card } from '@/components/ui/card'
import { Empty, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from '@/components/ui/empty'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { Terminal } from 'lucide-react'
import { When } from '@/lib/format'

/** By names who sent a command; rollouts link to their page. */
function By({ by }: { by: string }) {
  const [kind, id] = by.split(':', 2)
  if (kind === 'rollout' && id) {
    return <Link to="/ota/rollouts/$id" params={{ id }} className="underline underline-offset-4">Rollout {id}</Link>
  }
  return <>{by}</>
}

const statusVariant = (s: Command['status']) =>
  s === 'ok' ? 'success' : s === 'pending' ? 'secondary' : s === 'expired' ? 'outline' : 'error'

export function CommandsPage({ id }: { id: string }) {
  const { data } = useSuspenseQuery(commandsQuery(useOrgId(), id))
  if (data.length === 0) {
    return (
      <Empty className="rounded-xl border border-dashed">
        <EmptyHeader>
          <EmptyMedia variant="icon"><Terminal /></EmptyMedia>
          <EmptyTitle>No commands yet.</EmptyTitle>
          <EmptyDescription>Commands sent to this device appear here.</EmptyDescription>
        </EmptyHeader>
      </Empty>
    )
  }
  return (
    <Card className="overflow-hidden py-0">
      <Table aria-label="Commands">
        <TableHeader>
          <TableRow>
            <TableHead>Sent</TableHead>
            <TableHead>Command</TableHead>
            <TableHead>Status</TableHead>
            <TableHead>By</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {data.map((c) => (
            <TableRow key={c.id}>
              <TableCell className="whitespace-nowrap"><When at={c.created_at} /></TableCell>
              <TableCell><code>{c.name}</code></TableCell>
              <TableCell>
                <Badge variant={statusVariant(c.status)}>{c.reason ? `${c.status}: ${c.reason}` : c.status}</Badge>
              </TableCell>
              <TableCell><By by={c.created_by} /></TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </Card>
  )
}
