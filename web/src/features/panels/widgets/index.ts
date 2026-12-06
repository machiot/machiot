import type { ReactElement } from 'react'
import type { WidgetType } from '../doc'
import { Button } from './Button'
import { Chart } from './Chart'
import { Gauge } from './Gauge'
import { Led } from './Led'
import { NumberInput } from './NumberInput'
import { SliderWidget } from './SliderWidget'
import { Status } from './Status'
import { Switch } from './Switch'
import { Text } from './Text'
import type { WidgetProps } from './types'
import { Value } from './Value'

export const widgets: Record<WidgetType, (p: WidgetProps) => ReactElement> = {
  value: Value, led: Led, gauge: Gauge, chart: Chart, status: Status, text: Text,
  switch: Switch, button: Button, slider: SliderWidget, number: NumberInput,
}
