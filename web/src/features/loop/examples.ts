import type { Board, BoardPin } from '@/api/boards'
import type { Graph, GraphNode } from '@/api/loop'

/** Role is what an example needs a pin for; the picker turns it into a pin of the device's board. */
type Role = 'led' | 'out' | 'button' | 'adc' | 'pwm'
const modeOf: Record<Role, string> = { led: 'output', out: 'output', button: 'input_pullup', adc: 'adc', pwm: 'pwm' }

/**
 * pinPicker hands out distinct pins of board, one per call, that allow the role's mode. It prefers plain pins:
 * the onboard LED first for led and pwm, then pins that are not boot straps or I2C. undefined when none is left.
 * avoid lists pins it must never hand out, such as the I2C bus's.
 */
export function pinPicker(board: Board, avoid: number[] = []) {
  const used = new Set<number>(avoid)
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

/** todo is a step the example leaves to you, such as picking a REMOTE's source device. i2c: it reads or writes the board's I2C bus. */
export type Example = { id: string; title: string; about: string; todo?: string; i2c?: true; build: (pin: (r: Role) => number, board: Board) => Graph }

// x, y lay the nodes out left to right. Together the examples use every node type (examples.test.ts).
const n = (id: string, type: string, label: string, col: number, row: number, params?: GraphNode['params']): GraphNode => ({
  id, type, ...(params ? { params } : {}), label, x: 40 + col * 220, y: 60 + row * 130,
})
const w = (from: string, to: string, port = 0) => ({ from, to, port })
const pct = (board: Board, p: number) => Math.round((board.adc.max * p) / 100)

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
        n('report', 'EMIT_EVT', 'Report count', 3, 0, { name: 'press_count' }),
      ],
      wires: [w('button', 'pressed'), w('reset', 'reset_on'), w('pressed', 'count', 0), w('reset_on', 'count', 1), w('count', 'report')],
    }),
  },
  {
    id: 'two-way',
    title: 'Two-way switch',
    about: 'Either of two switches, such as at the top and bottom of a stair, flips the light. Both switches pull their pins to ground.',
    build: (pin) => ({
      nodes: [
        n('top', 'DIN', 'Top switch', 0, 0, { pin: pin('button'), pull: 'up' }),
        n('bottom', 'DIN', 'Bottom switch', 0, 1, { pin: pin('button'), pull: 'up' }),
        n('flip', 'XOR', 'Either flips', 1, 0),
        n('light', 'DOUT', 'Light', 2, 0, { pin: pin('out'), fail_safe: 0 }),
      ],
      wires: [w('top', 'flip', 0), w('bottom', 'flip', 1), w('flip', 'light')],
    }),
  },
  {
    id: 'two-hand',
    title: 'Two-hand start',
    about: 'A press runs only while both buttons are held, and only after half a second, so neither hand can be in the way. Both buttons pull their pins to ground.',
    build: (pin) => ({
      nodes: [
        n('left', 'DIN', 'Left button', 0, 0, { pin: pin('button'), pull: 'up' }),
        n('right', 'DIN', 'Right button', 0, 1, { pin: pin('button'), pull: 'up' }),
        n('left_on', 'NOT', 'Left pressed', 1, 0),
        n('right_on', 'NOT', 'Right pressed', 1, 1),
        n('both', 'AND', 'Both pressed', 2, 0),
        n('held', 'TON', 'Held 0.5 s', 3, 0, { ms: 500 }),
        n('press', 'DOUT', 'Press', 4, 0, { pin: pin('out'), fail_safe: 0 }),
      ],
      wires: [w('left', 'left_on'), w('right', 'right_on'), w('left_on', 'both', 0), w('right_on', 'both', 1), w('both', 'held'), w('held', 'press')],
    }),
  },
  {
    id: 'window-alarm',
    title: 'Open window alarm',
    about: 'Sounds a siren while any of three windows is open. Each window contact closes to ground when the window shuts.',
    build: (pin) => ({
      nodes: [
        n('w1', 'DIN', 'Window 1', 0, 0, { pin: pin('button'), pull: 'up' }),
        n('w2', 'DIN', 'Window 2', 0, 1, { pin: pin('button'), pull: 'up' }),
        n('w3', 'DIN', 'Window 3', 0, 2, { pin: pin('button'), pull: 'up' }),
        n('any', 'OR', 'Any open', 1, 0),
        n('siren', 'DOUT', 'Siren', 2, 0, { pin: pin('out'), fail_safe: 0 }),
      ],
      wires: [w('w1', 'any', 0), w('w2', 'any', 1), w('w3', 'any', 2), w('any', 'siren')],
    }),
  },
  {
    id: 'door-chime',
    title: 'Door chime',
    about: 'Beeps briefly when the door opens and longer when it closes. The door contact closes to ground when the door shuts.',
    build: (pin) => ({
      nodes: [
        n('door', 'DIN', 'Door open', 0, 0, { pin: pin('button'), pull: 'up' }),
        n('opened', 'RISE', 'Opened', 1, 0),
        n('closed', 'FALL', 'Closed', 1, 1),
        n('short', 'TP', 'Short beep', 2, 0, { ms: 200 }),
        n('long', 'TP', 'Long beep', 2, 1, { ms: 800 }),
        n('beep', 'OR', 'Either beep', 3, 0),
        n('buzzer', 'DOUT', 'Buzzer', 4, 0, { pin: pin('out'), fail_safe: 0 }),
      ],
      wires: [w('door', 'opened'), w('door', 'closed'), w('opened', 'short'), w('closed', 'long'), w('short', 'beep', 0), w('long', 'beep', 1), w('beep', 'buzzer')],
    }),
  },
  {
    id: 'doorbell',
    title: 'Doorbell',
    about: 'Rings a bell for a second when the button is pressed. The pin change wakes the loop at once instead of waiting for the next scan. The button pulls its pin to ground.',
    build: (pin) => ({
      nodes: [
        n('button', 'T_EDGE', 'Button pressed', 0, 0, { pin: pin('button'), edge: 'fall', pull: 'up' }),
        n('ring', 'TP', 'Ring 1 s', 1, 0, { ms: 1000 }),
        n('bell', 'DOUT', 'Bell', 2, 0, { pin: pin('out'), fail_safe: 0 }),
      ],
      wires: [w('button', 'ring'), w('ring', 'bell')],
    }),
  },
  {
    id: 'level-percent',
    title: 'Level as a percentage',
    about: "Scales an analog sensor's reading to 0–100 and reports it as telemetry, for the Telemetry tab. The device's build needs telemetry on.",
    build: (pin, board) => ({
      nodes: [
        n('sensor', 'AIN', 'Sensor', 0, 0, { pin: pin('adc') }),
        n('percent', 'MAP', 'Percent', 1, 0, { in_lo: 0, in_hi: board.adc.max, out_lo: 0, out_hi: 100 }),
        n('report', 'EMIT_TELEM', 'Level %', 2, 0, { name: 'level_pct' }),
      ],
      wires: [w('sensor', 'percent'), w('percent', 'report')],
    }),
  },
  {
    id: 'overload',
    title: 'Overload latch',
    about: 'Turns an alarm on the moment an analog reading rises past 80% of its range, and keeps it on until someone presses reset. The reset button pulls its pin to ground.',
    build: (pin, board) => ({
      nodes: [
        n('over', 'T_THRESH', 'Rose past 80%', 0, 0, { pin: pin('adc'), level: pct(board, 80), edge: 'rise' }),
        n('reset', 'DIN', 'Reset button', 0, 1, { pin: pin('button'), pull: 'up' }),
        n('reset_on', 'NOT', 'Reset pressed', 1, 1),
        n('latch', 'SR', 'Tripped', 2, 0),
        n('alarm', 'DOUT', 'Alarm', 3, 0, { pin: pin('out'), fail_safe: 1 }),
      ],
      wires: [w('over', 'latch', 0), w('reset', 'reset_on'), w('reset_on', 'latch', 1), w('latch', 'alarm')],
    }),
  },
  {
    id: 'heater',
    title: 'Proportional heater',
    about: 'Drives a heater harder the further the sensor is below a setpoint: (setpoint − reading) × 3 + 100, kept between 0 and 1000. Change the setpoint live after a deploy.',
    build: (pin, board) => ({
      nodes: [
        n('setpoint', 'PARAM', 'Setpoint', 0, 0, { name: 'setpoint', default: pct(board, 50), min: 0, max: board.adc.max }),
        n('sensor', 'AIN', 'Sensor', 0, 1, { pin: pin('adc') }),
        n('error', 'SUB', 'Below setpoint by', 1, 0),
        n('gain', 'CONST', 'Gain × 30', 1, 1, { value: 30 }),
        n('scaled', 'MUL', 'Error × gain', 2, 0),
        n('ten', 'CONST', '10', 2, 1, { value: 10 }),
        n('tenth', 'DIV', '÷ 10', 3, 0),
        n('base', 'CONST', 'Base 100', 3, 1, { value: 100 }),
        n('power', 'ADD', '+ base', 4, 0),
        n('limit', 'CLAMP', '0 to 1000', 5, 0, { lo: 0, hi: 1000 }),
        n('heater', 'PWM', 'Heater', 6, 0, { pin: pin('pwm') }),
      ],
      wires: [
        w('setpoint', 'error', 0), w('sensor', 'error', 1), w('error', 'scaled', 0), w('gain', 'scaled', 1), w('scaled', 'tenth', 0), w('ten', 'tenth', 1),
        w('tenth', 'power', 0), w('base', 'power', 1), w('power', 'limit'), w('limit', 'heater'),
      ],
    }),
  },
  {
    id: 'tank',
    title: 'Tank filling',
    about: 'Starts a pump when the level drops below 25% and stops it above 90%.',
    build: (pin, board) => ({
      nodes: [
        n('level', 'AIN', 'Level', 0, 0, { pin: pin('adc') }),
        n('low', 'CONST', 'Low (25%)', 0, 1, { value: pct(board, 25) }),
        n('high', 'CONST', 'High (90%)', 0, 2, { value: pct(board, 90) }),
        n('too_low', 'LT', 'Below low', 1, 0),
        n('full', 'GT', 'Above high', 1, 1),
        n('filling', 'SR', 'Filling', 2, 0),
        n('pump', 'DOUT', 'Pump', 3, 0, { pin: pin('out'), fail_safe: 0 }),
      ],
      wires: [w('level', 'too_low', 0), w('low', 'too_low', 1), w('level', 'full', 0), w('high', 'full', 1), w('too_low', 'filling', 0), w('full', 'filling', 1), w('filling', 'pump')],
    }),
  },
  {
    id: 'third-press',
    title: 'Unlock on the third press',
    about: 'Opens a lock once the button has been pressed three times; a reset button starts the count again. Both buttons pull their pins to ground.',
    build: (pin) => ({
      nodes: [
        n('button', 'DIN', 'Button', 0, 0, { pin: pin('button'), pull: 'up' }),
        n('reset', 'DIN', 'Reset button', 0, 1, { pin: pin('button'), pull: 'up' }),
        n('pressed', 'NOT', 'Pressed', 1, 0),
        n('reset_on', 'NOT', 'Reset pressed', 1, 1),
        n('count', 'CTU', 'Presses', 2, 0, { limit: 3 }),
        n('three', 'CONST', '3', 2, 1, { value: 3 }),
        n('third', 'EQ', 'Third press', 3, 0),
        n('lock', 'DOUT', 'Lock open', 4, 0, { pin: pin('out'), fail_safe: 0 }),
      ],
      wires: [w('button', 'pressed'), w('reset', 'reset_on'), w('pressed', 'count', 0), w('reset_on', 'count', 1), w('count', 'third', 0), w('three', 'third', 1), w('third', 'lock')],
    }),
  },
  {
    id: 'start-flash',
    title: 'Start-up light',
    about: 'Lights the LED for three seconds each time the loop starts, so you can see a restart.',
    build: (pin) => ({
      nodes: [n('boot', 'T_BOOT', 'Loop started', 0, 0), n('pulse', 'TP', '3 s on', 1, 0, { ms: 3000 }), n('led', 'DOUT', 'LED', 2, 0, { pin: pin('led'), fail_safe: 0 })],
      wires: [w('boot', 'pulse'), w('pulse', 'led')],
    }),
  },
  {
    id: 'follow-remote',
    title: 'Follow another device',
    about: "Copies another device's switch onto a light here, and turns the light off while that device cannot be heard from.",
    todo: 'Select Remote switch and pick the device and pin to follow in the inspector.',
    build: (pin) => ({
      nodes: [
        n('remote', 'REMOTE', 'Remote switch', 0, 0, { fallback: 0, on_stale: 'fallback' }),
        n('zero', 'CONST', '0', 0, 1, { value: 0 }),
        n('on', 'GT', 'Switch on', 1, 0),
        n('fresh', 'REMOTE_OK', 'Heard from', 1, 1),
        n('both', 'AND', 'On and heard', 2, 0),
        n('light', 'DOUT', 'Light', 3, 0, { pin: pin('out'), fail_safe: 0 }),
      ],
      wires: [w('remote', 'on', 0), w('zero', 'on', 1), w('remote', 'fresh'), w('on', 'both', 0), w('fresh', 'both', 1), w('both', 'light')],
    }),
  },
  {
    id: 'ads1115',
    title: 'Relay on an ADS1115 reading',
    about: 'Sets an ADS1115 at address 0x48 to read A0 continuously, then switches a relay on above about 2 V and off below about 1.5 V. A light shows whether the chip answers.',
    todo: 'Turn the I2C bus on in the I2C tab first, at the board default SDA and SCL pins.',
    i2c: true,
    build: (pin) => ({
      nodes: [
        // config 0x4283: A0 against GND, ±4.096 V, continuous, 128 samples a second
        n('config', 'CONST', 'ADS1115 config', 0, 0, { value: 0x4283 }),
        n('setup', 'I2C_WR', 'Set up ADC', 1, 0, { addr: 0x48, reg: 1, format: 'u16be' }),
        n('adc', 'I2C_RD', 'A0 reading', 0, 1, { addr: 0x48, reg: 0, format: 's16be', every_ms: 100 }),
        n('hot', 'HYST', 'Above 2 V', 1, 1, { lo: 12000, hi: 16000 }), // 1 count = 0.125 mV at ±4.096 V
        n('relay', 'DOUT', 'Relay', 2, 1, { pin: pin('out'), fail_safe: 0 }),
        n('ok', 'I2C_OK', 'ADC answers', 1, 2),
        n('led', 'DOUT', 'ADC light', 2, 2, { pin: pin('led'), fail_safe: 0 }),
      ],
      wires: [w('config', 'setup'), w('adc', 'hot'), w('hot', 'relay'), w('adc', 'ok'), w('ok', 'led')],
    }),
  },
  {
    id: 'counter-display',
    title: 'Counter on an I2C display',
    about: 'Counts button presses, resets on a second button, and shows the count on an I2C LCD or OLED. Both buttons pull their pins to ground.',
    todo: 'Turn the I2C bus on in the I2C tab first. For an SSD1306 OLED, select the Display node and set Driver to ssd1306 and Addr to 3c.',
    i2c: true,
    build: (pin) => ({
      nodes: [
        n('button', 'DIN', 'Count button', 0, 0, { pin: pin('button'), pull: 'up' }),
        n('reset', 'DIN', 'Reset button', 0, 1, { pin: pin('button'), pull: 'up' }),
        n('pressed', 'NOT', 'Pressed', 1, 0),
        n('reset_on', 'NOT', 'Reset pressed', 1, 1),
        n('count', 'CTU', 'Presses', 2, 0, { limit: 9999 }),
        n('display', 'I2C_DISP', 'Display', 3, 0, { driver: 'hd44780', addr: 0x27, line: 0, prefix: 'Count: ', backlight: 'on' }),
      ],
      wires: [w('button', 'pressed'), w('reset', 'reset_on'), w('pressed', 'count', 0), w('reset_on', 'count', 1), w('count', 'display')],
    }),
  },
]

/** exampleFor builds ex on board's pins, or undefined when the board lacks a pin it needs, or an I2C bus for an I2C example. */
export function exampleFor(ex: Example, board: Board): Graph | undefined {
  const busPins = board.i2c?.pins.flatMap((p) => [p.sda, p.scl]) ?? []
  if (ex.i2c && !busPins.length) return undefined
  const pick = pinPicker(board, ex.i2c ? busPins : [])
  const none = new Error('no pin')
  try {
    return ex.build((r) => {
      const p = pick(r)
      if (p === undefined) throw none
      return p
    }, board)
  } catch (e) {
    if (e === none) return undefined
    throw e // a bug in build, not a board that lacks a pin
  }
}
