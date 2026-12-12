export type BoardPin = { p: number; label: string; modes?: string[]; reserved?: string; input_only?: boolean }
export type BoardI2c = { pins: { sda: number; scl: number }[]; hz: number[]; max_xfer: number }
export type Board = { id: string; name: string; mcu?: string; caps: string[]; adc: { bits: number; max: number }; pins: BoardPin[]; network?: string[]; i2c?: BoardI2c; limits?: { tasks?: Record<string, { min_ms: number; max_ms: number }> } }

// ponytail: a new board needs a dashboard rebuild; it ships in the same binary anyway.
const files = import.meta.glob<Board>('../../../profiles/*.json', { eager: true, import: 'default' })

export const boards: Board[] = Object.values(files).sort((a, b) => a.id.localeCompare(b.id))

export function boardOf(id: string): Board | undefined {
  return boards.find((b) => b.id === id)
}
