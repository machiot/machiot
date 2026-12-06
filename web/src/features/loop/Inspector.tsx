import type { Board } from '@/api/boards'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { NativeSelect } from '@/components/ui/native-select'
import type { OpData, OpNode } from './graph'
import { opByName, pinMode, titleOf, type Field } from './ops'
import { PinPicker } from './PinPicker'
import { SourcePicker, type Source } from './SourcePicker'

const box = 'space-y-3 rounded-2xl border bg-card p-3 text-sm'
const names: Record<string, string> = {
  ms: 'Time (ms)', freq: 'Frequency (Hz)', lo: 'Low', hi: 'High', in_lo: 'Input low', in_hi: 'Input high',
  out_lo: 'Output low', out_hi: 'Output high', on_stale: 'When stale', default: 'Default', value: 'Value',
  backlight: 'Backlight (LCD)',
}
const title = (s: string) => names[s] ?? s[0].toUpperCase() + s.slice(1).replaceAll('_', ' ')

/** Inspector edits the selected node's label and params; a viewer sees them disabled. */
export function Inspector({ node, board, deviceId, canEdit, onChange, onDelete }: {
  node: OpNode | undefined; board: Board | undefined; deviceId: string; canEdit: boolean
  onChange: (d: Partial<OpData>) => void; onDelete: () => void
}) {
  if (!node)
    return (
      <aside aria-label="Inspector" className={box}>
        <p className="text-muted-foreground">Select a node to edit it.</p>
        {canEdit && <p className="text-muted-foreground text-xs">Add nodes from the list, then drag from a node's right dot to another's left dot to wire them.</p>}
      </aside>
    )
  const { type, params, label } = node.data
  const set = (name: string, v: unknown) => onChange({ params: { ...params, [name]: v } })
  return (
    <aside aria-label="Inspector" className={box}>
      <div>
        <h3 className="font-medium">{titleOf(type)}</h3>
        {opByName[type] && <p className="text-muted-foreground text-xs">{opByName[type].hint}</p>}
        <p className="font-mono text-muted-foreground text-[11px]">{type} · {node.id}</p>
      </div>
      <div className="space-y-1">
        <Label htmlFor="loop-label">Label</Label>
        <Input id="loop-label" value={label} disabled={!canEdit} onChange={(e) => onChange({ label: e.target.value })} />
      </div>
      {opByName[type]?.fields.map((f) =>
        f.kind === 'pin' ? (
          <PinPicker
            key={f.name}
            board={board}
            deviceId={deviceId}
            mode={pinMode(type, params)}
            value={typeof params.pin === 'number' ? params.pin : undefined}
            disabled={!canEdit}
            onPick={(p) => set('pin', p)}
          />
        ) : (
          <div key={f.name} className="space-y-1">
            <Label htmlFor={`loop-${f.name}`}>{title(f.name)}</Label>
            <FieldInput id={`loop-${f.name}`} self={deviceId} f={f} v={params[f.name]} disabled={!canEdit} onSet={(v) => set(f.name, v)} />
          </div>
        ),
      )}
      {canEdit && (
        <Button size="sm" variant="outline" onClick={onDelete}>
          Delete node
        </Button>
      )}
    </aside>
  )
}

function FieldInput({ id, self, f, v, disabled, onSet }: {
  id: string; self: string; f: Field; v: unknown; disabled: boolean; onSet: (v: unknown) => void
}) {
  if (f.kind === 'enum')
    return (
      <NativeSelect id={id} value={String(v ?? f.options![0])} disabled={disabled} onChange={(e) => onSet(e.target.value)}>
        {f.options!.map((o) => <option key={o}>{o}</option>)}
      </NativeSelect>
    )
  if (f.kind === 'source') return <SourcePicker id={id} self={self} value={v as Source | undefined} disabled={disabled} onSet={onSet} />
  if (f.kind === 'hex') {
    const n = (s: string) => (/^[0-9a-f]{1,2}$/i.test(s) ? parseInt(s, 16) : undefined) // only what fits a byte
    return (
      <div className="flex items-center gap-1">
        <span className="text-sm text-muted-foreground">0x</span>
        <Input
          id={id}
          value={typeof v === 'number' ? v.toString(16) : ''}
          placeholder="48"
          required={f.required}
          disabled={disabled}
          onChange={(e) => {
            const s = e.target.value
            if (s !== '' && n(s) === undefined) return // not a byte: keep the previous value
            onSet(n(s))
          }}
        />
      </div>
    )
  }
  const num = f.kind === 'int'
  return (
    <Input
      id={id}
      type={num ? 'number' : 'text'}
      value={v === undefined ? '' : String(v)}
      required={f.required}
      min={num ? f.min : undefined}
      max={num ? f.max : undefined}
      maxLength={num ? undefined : f.max}
      disabled={disabled}
      onChange={(e) => onSet(e.target.value === '' ? undefined : num ? Number(e.target.value) : e.target.value)}
    />
  )
}
