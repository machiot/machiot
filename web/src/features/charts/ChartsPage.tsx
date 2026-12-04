import { useSuspenseQuery } from '@tanstack/react-query'
import { deviceQuery } from '@/api/devices'
import { useOrgId } from '@/app/session'

/** ChartsPage frames Grafana's IoT pins dashboard (served by machiotd under /grafana/) for one device. */
export function ChartsPage({ id }: { id: string }) {
  const { data: d } = useSuspenseQuery(deviceQuery(useOrgId(), id))
  const dash = `/grafana/d/iot-pins/iot-pins?var-device=${encodeURIComponent(id)}`
  const theme = document.documentElement.classList.contains('dark') ? 'dark' : 'light'
  return (
    <div className="space-y-2">
      <a href={dash} target="_blank" rel="noreferrer" className="text-gold text-sm hover:underline dark:text-signal">
        Open in Grafana
      </a>
      <iframe title={`Charts for ${d.name || d.id}`} src={`${dash}&kiosk&theme=${theme}`} className="h-[75vh] w-full rounded-md border" />
    </div>
  )
}
