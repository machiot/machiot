import { useQuery } from '@tanstack/react-query'
import { seriesQuery } from '@/api/telemetry'
import { useOrgId } from '@/app/session'
import { LineChart } from '@/components/LineChart'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Card, CardPanel } from '@/components/ui/card'
import { NativeSelect } from '@/components/ui/native-select'

// ponytail: the range lives in component state; move it to a search param if people share chart links.
export const ranges = [
  [900, '15 min'],
  [3600, '1 hour'],
  [21600, '6 hours'],
  [86400, '24 hours'],
  [604800, '7 days'],
] as const

export function RangeSelect({ value, onChange }: { value: number; onChange: (range: number) => void }) {
  return (
    <label className="flex items-center gap-2 text-sm">
      Range
      <NativeSelect value={value} onChange={(e) => onChange(Number(e.target.value))}>
        {ranges.map(([s, label]) => (
          <option key={s} value={s}>
            {label}
          </option>
        ))}
      </NativeSelect>
    </label>
  )
}

/** Chart draws the given keys of one device over the last `range` seconds. */
export function Chart({ deviceId, keys, range, label }: { deviceId: string; keys: string[]; range: number; label: string }) {
  const { data, error } = useQuery(seriesQuery(useOrgId(), deviceId, keys, range))
  if (error)
    return (
      <Alert variant="error">
        <AlertDescription>{error.message}</AlertDescription>
      </Alert>
    )
  const now = Date.now()
  return (
    <Card className="py-0">
      <CardPanel className="p-0">
        <LineChart label={label} series={data ?? []} from={now - range * 1000} to={now} />
      </CardPanel>
    </Card>
  )
}
