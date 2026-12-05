import type { Board, BoardPin } from '@/api/boards'
import type { Graph, GraphNode } from '@/api/loop'

/** Role is what an example needs a pin for; the picker turns it into a pin of the device's board. */
type Role = 'led' | 'out' | 'button' | 'adc' | 'pwm'
const modeOf: Record<Role, string> = { led: 'output', out: 'output', button: 'input_pullup', adc: 'adc', pwm: 'pwm' }

/**
 * pinPicker hands out distinct pins of board, one per call, that allow the role's mode. It prefers plain pins:
 * the onboard LED first for led and pwm, then pins that are not boot straps or I2C. undefined when none is left.
 */
export function pinPicker(board: Board) {
  const used = new Set<number>()
  const rank = ({ label, input_only }: BoardPin, role: Role) =>
    ((role === 'led' || role === 'pwm') && /LED/.test(label) ? 0 : 2) + (/boot strap/.test(label) ? 2 : 0) + (/SDA|SCL/.test(label) ? 1 : 0) +
    (role === 'adc' && !input_only ? 1 : 0) // keep pins that can drive free
  return (role: Role): number | undefined => {
    const p = board.pins
      .filter((p) => !p.reserved && !used.has(p.p) && p.modes?.includes(modeOf[role]))
      .sort((a, b) => rank(a, role) - rank(b, role) || a.p - b.p)[0]
    if (p) used.add(p.p)
    return p?.p
  }
}

export type Example = { id: string; title: string; about: string; build: (pin: (r: Role) => number, board: Board) => Graph }

// x, y lay the nodes out left to right; every example also passes the server's checks (examples.test.ts).
const n = (id: string, type: string, label: string, col: number, row: number, params?: GraphNode['params']): GraphNode => ({
  id, type, ...(params ? { params } : {}), label, x: 40 + col * 220, y: 60 + row * 130,
})
const w = (from: string, to: string, port = 0) => ({ from, to, port })

export const examples: Example[] = [
  {
    id: 'blink',
    title: 'Blink',
    about: 'Flashes the LED once a second: a tick every second starts a half-second pulse.',
    build: (pin) => ({
      nodes: [n('tick', 'T_TICK', 'Every second', 0, 0, { ms: 1000 }), n('pulse', 'TP', 'Half a second on', 1, 0, { ms: 500 }), n('led', 'DOUT', 'LED', 2, 0, { pin: pin('led'), fail_safe: 0 })],
      wires: [w('tick', 'pulse'), w('pulse', 'led')],
    }),
  },
  {
    id: 'timed-light',
    title: 'Timed light',
    about: 'A push button turns a light on, and it stays on for 30 seconds after the button is let go. The button pulls the pin to ground.',
    build: (pin) => ({
      nodes: [
        n('button', 'DIN', 'Button', 0, 0, { pin: pin('button'), pull: 'up' }),
        n('pressed', 'NOT', 'Pressed', 1, 0),
        n('hold', 'TOF', 'Keep on 30 s', 2, 0, { ms: 30000 }),
        n('light', 'DOUT', 'Light', 3, 0, { pin: pin('out'), fail_safe: 0 }),
      ],
      wires: [w('button', 'pressed'), w('pressed', 'hold'), w('hold', 'light')],
    }),
  },
  {
    id: 'start-stop',
    title: 'Start and stop buttons',
    about: 'One button switches a motor on and another switches it off; stop wins when both are pressed. Both buttons pull their pins to ground.',
    build: (pin) => ({
      nodes: [
        n('start', 'DIN', 'Start button', 0, 0, { pin: pin('button'), pull: 'up' }),
        n('stop', 'DIN', 'Stop button', 0, 1, { pin: pin('button'), pull: 'up' }),
        n('start_on', 'NOT', 'Start pressed', 1, 0),
        n('stop_on', 'NOT', 'Stop pressed', 1, 1),
        n('latch', 'SR', 'Running', 2, 0),
        n('motor', 'DOUT', 'Motor', 3, 0, { pin: pin('out'), fail_safe: 0 }),
      ],
      wires: [w('start', 'start_on'), w('stop', 'stop_on'), w('start_on', 'latch', 0), w('stop_on', 'latch', 1), w('latch', 'motor')],
    }),
  },
  {
    id: 'fan',
    title: 'Fan on a high reading',
    about: 'Runs a fan while an analog sensor reads above 60% of its range, and stops it below 50%, so it does not flicker around one level.',
    build: (pin, board) => ({
      nodes: [
        n('sensor', 'AIN', 'Sensor', 0, 0, { pin: pin('adc') }),
        n('high', 'HYST', 'Too high', 1, 0, { lo: Math.round(board.adc.max * 0.5), hi: Math.round(board.adc.max * 0.6) }),
        n('fan', 'DOUT', 'Fan', 2, 0, { pin: pin('out'), fail_safe: 0 }),
      ],
      wires: [w('sensor', 'high'), w('high', 'fan')],
    }),
  },
  {
    id: 'dimmer',
    title: 'Dimmer',
    about: 'Sets the LED brightness from a parameter, 0 to 1000. After a deploy, change it above the canvas without deploying again. A board whose LED lights when its pin is low shows a higher value dimmer.',
    build: (pin) => ({
      nodes: [
        n('brightness', 'PARAM', 'Brightness', 0, 0, { name: 'brightness', default: 300, min: 0, max: 1000 }),
        n('led', 'PWM', 'LED', 1, 0, { pin: pin('pwm') }),
      ],
      wires: [w('brightness', 'led')],
    }),
  },
  {
    id: 'counter',
    title: 'Press counter',
    about: 'Counts button presses and reports each new count as an event; a second button resets it. Both buttons pull their pins to ground.',
    build: (pin) => ({
      nodes: [
        n('button', 'DIN', 'Button', 0, 0, { pin: pin('button'), pull: 'up' }),
        n('reset', 'DIN', 'Reset button', 0, 1, { pin: pin('button'), pull: 'up' }),
        n('pressed', 'NOT', 'Pressed', 1, 0),
        n('reset_on', 'NOT', 'Reset pressed', 1, 1),
        n('count', 'CTU', 'Presses', 2, 0, { limit: 9999 }),
        n('report', 'EMIT_EVT', 'Report count', 3, 0),
      ],
      wires: [w('button', 'pressed'), w('reset', 'reset_on'), w('pressed', 'count', 0), w('reset_on', 'count', 1), w('count', 'report')],
    }),
  },
]

/** exampleFor builds ex on board's pins, or undefined when the board lacks a pin it needs. */
export function exampleFor(ex: Example, board: Board): Graph | undefined {
  const pick = pinPicker(board)
  try {
    return ex.build((r) => {
      const p = pick(r)
      if (p === undefined) throw new Error(`no ${r} pin`)
      return p
    }, board)
  } catch {
    return undefined
  }
}
