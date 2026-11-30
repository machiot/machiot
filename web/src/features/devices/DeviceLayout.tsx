import { useSuspenseQuery } from '@tanstack/react-query'
import { Link, Outlet } from '@tanstack/react-router'
import { useSendCommand } from '@/api/commands'
import { boardOf } from '@/api/boards'
import { capsOf, deviceQuery } from '@/api/devices'
import { hasRole, useOrgId, useSession } from '@/app/session'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Presence } from './Presence'
import { version } from '@/lib/format'

// A tab with cap shows only when the running image reports it, or its board profile lists it before the
// first hello. Loop keys on the profile instead: a direct image reports no loop cap, and the
// tab is where a loop gets deployed to it. Firmware keys on the profile's ota cap. The Charts tab shows only when the server serves Grafana.
const tabs = [
  { to: '/devices/$id/pins', label: 'Pins' },
  { to: '/devices/$id/i2c', label: 'I2C', cap: 'i2c' },
  { to: '/devices/$id/loop', label: 'Loop', board: 'loop' },
  { to: '/devices/$id/firmware', label: 'Firmware', board: 'ota' },
  { to: '/devices/$id/health', label: 'Health' },
  { to: '/devices/$id/charts', label: 'Charts', grafana: true },
  { to: '/devices/$id/commands', label: 'Commands' },
] as const

export function DeviceLayout({ id }: { id: string }) {
  const { data: d } = useSuspenseQuery(deviceQuery(useOrgId(), id))
  const reboot = useSendCommand(id)
  const session = useSession()
  const canReboot = hasRole(session, 'operator') && d.status !== 'revoked'
  const caps = capsOf(d)
  const shown = tabs.filter(
    (t) =>
      (!('cap' in t) || caps.includes(t.cap)) &&
      (!('board' in t) || !!boardOf(d.board)?.caps.includes(t.board)) &&
      (!('grafana' in t) || session.grafana),
  )
  return (
    <section className="space-y-4">
      <header className="flex flex-wrap items-center gap-x-3 gap-y-1">
        <h1 className="font-semibold text-2xl">{d.name || d.id}</h1>
        <Presence device={d} />
        <p className="w-full text-muted-foreground text-sm sm:w-auto">
          {boardOf(d.board)?.name ?? d.board} · firmware {d.fw_version ? version(d.fw_version) : 'unknown'}
        </p>
        {canReboot && (
          <Button
            size="sm"
            variant="outline"
            className="ml-auto"
            disabled={reboot.isPending}
            onClick={() => window.confirm(`Reboot ${d.name || d.id}?`) && reboot.mutate({ name: 'reboot' })}
          >
            Reboot
          </Button>
        )}
        {reboot.isError && (
          <Alert variant="error" className="w-full">
            <AlertDescription>{reboot.error.message}</AlertDescription>
          </Alert>
        )}
      </header>
      <nav aria-label="Device" className="flex gap-1 border-b text-sm">
        {shown.map((t) => (
          <Link
            key={t.to}
            to={t.to}
            params={{ id }}
            className="-mb-px border-b-2 border-transparent px-3 pt-1 pb-2.5 font-medium text-muted-foreground transition-colors hover:text-foreground data-[status=active]:border-primary data-[status=active]:text-foreground"
          >
            {t.label}
          </Link>
        ))}
      </nav>
      <Outlet />
    </section>
  )
}
