import type { SourceKind, WidgetType } from '../doc'

export type Spec = {
  label: string
  kind: 'display' | 'control' | 'layout'
  sources: SourceKind[]
  min: number
  max: number
  size: [number, number]
  minSize: [number, number]
}

/** specs mirrors server/internal/panels/widgets.json; registry.test.ts keeps them equal. */
export const specs: Record<WidgetType, Spec> = {
  value: { label: 'Value', kind: 'display', sources: ['pin', 'telemetry', 'param'], min: 1, max: 8, size: [3, 2], minSize: [2, 2] },
  led: { label: 'LED', kind: 'display', sources: ['pin', 'presence', 'loop'], min: 1, max: 8, size: [3, 2], minSize: [2, 1] },
  gauge: { label: 'Gauge', kind: 'display', sources: ['pin', 'telemetry', 'param'], min: 1, max: 4, size: [3, 3], minSize: [2, 2] },
  chart: { label: 'Line chart', kind: 'display', sources: ['telemetry'], min: 1, max: 8, size: [6, 4], minSize: [4, 3] },
  status: { label: 'Device status', kind: 'display', sources: ['presence'], min: 1, max: 16, size: [4, 3], minSize: [3, 2] },
  switch: { label: 'Switch', kind: 'control', sources: ['pin'], min: 1, max: 16, size: [3, 2], minSize: [2, 2] },
  button: { label: 'Button', kind: 'control', sources: ['pin', 'param'], min: 1, max: 16, size: [3, 2], minSize: [2, 1] },
  slider: { label: 'Slider', kind: 'control', sources: ['pin', 'param'], min: 1, max: 16, size: [4, 2], minSize: [3, 2] },
  number: { label: 'Number input', kind: 'control', sources: ['pin', 'param'], min: 1, max: 16, size: [3, 2], minSize: [2, 2] },
  text: { label: 'Text', kind: 'layout', sources: [], min: 0, max: 0, size: [4, 2], minSize: [2, 1] },
}
