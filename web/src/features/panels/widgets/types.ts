import type { PanelWidget } from '@/api/panels'

export type WidgetProps = { widget: PanelWidget; editing: boolean }
export const opt = <T,>(w: { options?: PanelWidget['options'] }, k: string, d: T): T => ((w.options as Record<string, unknown> | undefined)?.[k] as T) ?? d
