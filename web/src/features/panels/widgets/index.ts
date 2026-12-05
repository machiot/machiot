import type { ReactElement } from 'react'
import type { WidgetType } from '../doc'
import { Chart } from './Chart'
import { Gauge } from './Gauge'
import { Led } from './Led'
import { Status } from './Status'
import { Text } from './Text'
import type { WidgetProps } from './types'
import { Value } from './Value'

export const widgets: Record<WidgetType, (p: WidgetProps) => ReactElement> = {
  value: Value, led: Led, gauge: Gauge, chart: Chart, status: Status, text: Text,
  switch: Text, button: Text, slider: Text, number: Text, // Task 9 replaces these with the controls
}
