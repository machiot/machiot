import { CircleAlert } from 'lucide-react'
import type { Deploy, Stage } from '@/api/deploys'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { cn } from '@/lib/utils'

const steps: Stage[] = ['queued', 'building', 'signing', 'flashing', 'verifying', 'done']
const title = (s: string) => s[0].toUpperCase() + s.slice(1)

/** DeployProgress is one deploy: its stages, the version it builds, its error, and the tail of the build log. */
export function DeployProgress({ deploy }: { deploy: Deploy }) {
  const failed = deploy.stage === 'failed'
  const at = steps.indexOf(deploy.stage)
  return (
    <section aria-label="Deploy" className="space-y-2 rounded-2xl border bg-card p-3 text-sm">
      <div className="flex flex-wrap items-center gap-3">
        <ol aria-label="Stages" className="flex flex-wrap gap-1.5 text-xs">
          {steps.map((s, i) => (
            <li
              key={s}
              aria-current={i === at ? 'step' : undefined}
              className={cn('rounded-full border px-2 py-0.5 text-muted-foreground', i < at && 'text-foreground', i === at && 'border-primary font-medium text-foreground')}
            >
              {title(s)}
            </li>
          ))}
        </ol>
        <span className="font-mono text-muted-foreground text-xs">{deploy.version}</span>
      </div>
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
