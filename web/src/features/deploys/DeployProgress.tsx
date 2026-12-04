import { useQuery } from '@tanstack/react-query'
import { CircleAlert } from 'lucide-react'
import type { Deploy, Stage } from '@/api/deploys'
import { desktopTasksQuery, taskDetail } from '@/api/desktop'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Progress } from '@/components/ui/progress'
import { cn } from '@/lib/utils'

const steps: Stage[] = ['queued', 'building', 'signing', 'flashing', 'verifying', 'done']
const title = (s: string) => s[0].toUpperCase() + s.slice(1)
// What the running stage is doing; none of them reports a size, so the bars are indeterminate.
const doing: Partial<Record<Stage, string>> = {
  queued: 'Waiting for the firmware builder',
  building: 'Building the firmware (about a minute; the first build takes longer)',
  signing: 'Signing the image',
  flashing: 'The device downloads and installs the image',
  verifying: 'Waiting for the device to restart on the new image',
}

/** DeployProgress is one deploy: its stages, the version it builds, its error, and the tail of the build log. */
export function DeployProgress({ deploy }: { deploy: Deploy }) {
  const failed = deploy.stage === 'failed'
  const at = steps.indexOf(deploy.stage)
  const now = doing[deploy.stage]
  // Desktop mode: the builder may still be installing (Python, PlatformIO, toolchains) while queued.
  const tasks = useQuery({ ...desktopTasksQuery(1000), enabled: deploy.stage === 'queued' || deploy.stage === 'building' })
  const installing = (tasks.data ?? []).filter((t) => t.state === 'running' && t.id === 'builder')
  return (
    <section aria-label="Deploy" className="space-y-2 rounded-2xl border bg-card p-3 text-sm">
      <div className="flex flex-wrap items-center gap-3">
        <ol aria-label="Stages" className="flex flex-wrap gap-1.5 text-xs">
          {steps.map((s, i) => (
            <li
              key={s}
              aria-current={i === at ? 'step' : undefined}
              className={cn('rounded-full border px-2 py-0.5 text-muted-foreground', i < at && 'text-foreground', i === at && 'border-gold font-medium text-foreground dark:border-signal')}
            >
              {title(s)}
            </li>
          ))}
        </ol>
        <span className="font-mono text-muted-foreground text-xs">{deploy.version}</span>
      </div>
      {now && <Progress label={now} />}
      {installing.map((t) => (
        <Progress key={t.id} label={t.label} value={t.done} max={t.total} detail={taskDetail(t)} />
      ))}
      {failed && (
        <Alert variant="error">
          <CircleAlert />
          <AlertDescription>{`${deploy.error || 'The deploy failed'}. The device still runs its previous image.`}</AlertDescription>
        </Alert>
      )}
      {deploy.log_tail && (
        <details open={deploy.stage === 'building' || failed}>
          <summary className="cursor-pointer text-muted-foreground text-xs">Build log</summary>
          <pre aria-label="Build log" className="mt-1 max-h-64 overflow-auto rounded-lg bg-muted p-2 font-mono text-xs">
            {deploy.log_tail}
          </pre>
        </details>
      )}
    </section>
  )
}
