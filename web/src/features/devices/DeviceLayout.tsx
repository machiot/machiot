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
import { useConfirm } from '@/hooks/use-confirm'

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
  const confirm = useConfirm()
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
      {confirm.dialog}
      <header className="flex flex-wrap items-center gap-x-3 gap-y-1">
        <h1 className="font-medium text-2xl">{d.name || d.id}</h1>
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
            onClick={async () => (await confirm.ask({ title: `Reboot ${d.name || d.id}?`, action: 'Reboot' })) && reboot.mutate({ name: 'reboot' })}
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
      <nav aria-label="Device" className="flex gap-1 overflow-x-auto text-sm shadow-[inset_0_-1px_0_var(--color-border)] [scrollbar-width:none]">
        {shown.map((t) => (
          <Link
            key={t.to}
            to={t.to}
            params={{ id }}
            className="shrink-0 whitespace-nowrap border-b-2 border-transparent px-3 pt-1 pb-2.5 font-medium text-muted-foreground outline-none transition-colors hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-inset data-[status=active]:border-gold dark:data-[status=active]:border-signal data-[status=active]:text-foreground"
          >
            {t.label}
          </Link>
        ))}
      </nav>
      <Outlet />
    </section>
  )
}
