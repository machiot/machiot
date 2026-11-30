import type { Device } from '@/api/devices'
import { Badge } from '@/components/ui/badge'
import { cn } from '@/lib/utils'

export function Presence({ device }: { device: Device }) {
  if (device.status === 'revoked') return <Badge variant="outline">revoked</Badge>
  return (
    <Badge variant={device.online ? 'success' : 'secondary'} className="gap-1.5">
      <span aria-hidden className={cn('size-1.5 rounded-full', device.online ? 'bg-success' : 'bg-muted-foreground/40')} />
      {device.online ? 'online' : 'offline'}
    </Badge>
  )
}
