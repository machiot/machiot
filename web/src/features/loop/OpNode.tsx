import { Handle, Position, type NodeProps } from '@xyflow/react'
import { cn } from '@/lib/utils'
import type { OpNode } from './graph'
import { opByName, titleOf, type Group, type PortType } from './ops'

// Important (!) utilities: React Flow's stylesheet is unlayered, so it beats Tailwind's utilities layer.
export const dot: Record<PortType, string> = { bool: 'bg-info!', num: 'bg-warning!', any: 'bg-muted-foreground!', remote: 'bg-violet-500!', i2c: 'bg-cyan-500!' }
export const typeName: Record<PortType, string> = { bool: 'boolean', num: 'number', any: 'boolean or number', remote: 'a REMOTE node', i2c: 'an I2C_RD node' }
/** accent is the group's colour: the node's top stripe and the palette's dot. */
export const accent: Record<Group, string> = {
  'Inputs and outputs': 'bg-emerald-500',
  Logic: 'bg-sky-500',
  Compare: 'bg-indigo-500',
  Math: 'bg-amber-500',
  'Timers and state': 'bg-rose-500',
  Triggers: 'bg-fuchsia-500',
  Values: 'bg-slate-500',
  I2C: 'bg-cyan-500',
  Emit: 'bg-teal-500',
}

/** OpNodeView draws a node: name, kind and pin, a handle per input on the left and the output on the right. */
export function OpNodeView({ data, selected }: NodeProps<OpNode>) {
  const op = opByName[data.type]
  const pin = data.params.pin
  const sub = [data.label && titleOf(data.type), typeof pin === 'number' && `GPIO ${pin}`].filter(Boolean).join(' · ')
  return (
    <div
      title={op?.hint}
      className={cn(
        'min-w-36 overflow-hidden rounded-lg border bg-background text-xs shadow-sm',
        selected && 'border-ring ring-2 ring-ring/24',
        data.error && 'border-destructive ring-2 ring-destructive/24',
      )}
    >
      {op && <div className={cn('h-1', accent[op.group])} />}
      <div className="flex items-start justify-between gap-3 px-3 pt-2 pb-1.5">
        <div>
          <div className="font-medium text-sm leading-tight">{data.label || titleOf(data.type)}</div>
          {sub && <div className="text-muted-foreground">{sub}</div>}
        </div>
        {data.live !== undefined && (
          <div aria-label="Live value" className="rounded bg-muted px-1.5 py-0.5 font-medium font-mono tabular-nums">{data.live}</div>
        )}
      </div>
      {data.error && <div className="max-w-56 border-destructive/24 border-t bg-destructive/4 px-3 py-1 text-destructive-foreground">{data.error}</div>}
      {(op?.ins.length ?? 0) > 0 && (
        <div className="space-y-0.5 border-t py-1">
          {op!.ins.map((p, i) => (
            <div key={i} className="relative px-3 text-[11px] text-muted-foreground">
              <Handle id={`in${i}`} type="target" position={Position.Left} title={`${p.name}: ${typeName[p.type]}`} className={cn('size-2.5!', dot[p.type])} />
              {p.name}
              {p.optional && ' (optional)'}
            </div>
          ))}
        </div>
      )}
      {op && <Handle id="out" type="source" position={Position.Right} title={`out: ${typeName[op.out]}`} className={cn('size-2.5!', dot[op.out])} />}
    </div>
  )
}
