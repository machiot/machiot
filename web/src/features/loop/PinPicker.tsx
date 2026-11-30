import type { Board } from '@/api/boards'
import { NativeSelect } from '@/components/ui/native-select'
import { BoardDiagram } from '@/features/pins/BoardDiagram'
import { layouts } from '@/features/pins/layouts'
import type { Row } from '@/features/pins/PinsPage'

/** pickRows marks each pin the mode does not fit as reserved, so BoardDiagram leaves it unclickable. */
export function pickRows(board: Board | undefined, mode: string): Row[] {
  return (board?.pins ?? []).map((bp) => ({ ...bp, reserved: bp.reserved ?? (bp.modes?.includes(mode) ? undefined : `cannot be ${mode}`) }))
}

// ponytail: fit comes from the profile only; pins the server reserves at run time (the I2C bus)
// fail at compile with reserved_pin. Pass pinsQuery rows in if that proves confusing.
/** PinPicker is the Pins tab's board drawing; only pins whose modes fit can be chosen. */
export function PinPicker({ board, deviceId, mode, value, disabled, onPick }: {
  board: Board | undefined; deviceId: string; mode: string; value: number | undefined; disabled: boolean; onPick: (p: number) => void
}) {
  const rows = pickRows(board, mode)
  const variants = board && layouts[board.id]
  return (
    <div role="group" aria-label="Pin" className="space-y-2">
      <p>
        <span className="font-medium">Pin</span>{' '}
        <span className="text-muted-foreground">{value === undefined ? 'not chosen' : `GPIO ${value}`} · {mode}</span>
      </p>
      {!disabled &&
        (variants ? (
          <BoardDiagram variants={variants} rows={rows} board={board} deviceId={deviceId} selected={value} onSelect={onPick} />
        ) : (
          <NativeSelect aria-label="Pin" value={value ?? ''} onChange={(e) => onPick(Number(e.target.value))}>
            <option value="" disabled>Choose a pin</option>
            {rows.filter((r) => !r.reserved).map((r) => (
              <option key={r.p} value={r.p}>{r.label}</option>
            ))}
          </NativeSelect>
        ))}
    </div>
  )
}
