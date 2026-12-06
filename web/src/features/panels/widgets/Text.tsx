import { WidgetFrame } from '../WidgetFrame'
import { opt, type WidgetProps } from './types'

export function Text({ widget }: WidgetProps) {
  return (
    <WidgetFrame widget={widget}>
      <p className="whitespace-pre-wrap text-base">{opt(widget, 'body', '')}</p>
    </WidgetFrame>
  )
}
