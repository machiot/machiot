// The editor's view of each opcode (docs/loop.md, Opcodes and Graph). Names and input counts
// must match spec/loop/opcodes.json; ops.test.ts checks that.

/** A port carries a boolean (0/1) or a number; any takes either; remote takes only a REMOTE node, i2c only an I2C_RD. */
export type PortType = 'bool' | 'num' | 'any' | 'remote' | 'i2c'
export type Port = { name: string; type: PortType; optional?: boolean }
/** Field is one param as docs/loop.md §Graph names it. An enum defaults to its first option. hex is an int the inspector shows and takes in base 16, as I2C addresses are written. */
export type Field = {
  name: string; kind: 'int' | 'hex' | 'text' | 'enum' | 'pin' | 'source'; required?: boolean; min?: number; max?: number; options?: string[]
}
export type Params = Record<string, unknown>

/** groups is the palette, by node group. */
export const groups = ['Inputs and outputs', 'Logic', 'Compare', 'Math', 'Timers and state', 'Triggers', 'Values', 'I2C', 'Emit'] as const
export type Group = (typeof groups)[number]
/** title is the name people read; name stays the opcode the graph stores. hint is one line for the palette and inspector. */
export type Op = { name: string; title: string; hint: string; group: Group; ins: Port[]; out: PortType; fields: Field[] }

const about: Record<string, [title: string, hint: string]> = {
  DIN: ['Digital input', 'Reads a pin as on or off'],
  AIN: ['Analog input', 'Reads a pin as a number'],
  DOUT: ['Digital output', 'Switches a pin on or off'],
  PWM: ['PWM output', 'Drives a pin with a duty cycle'],
  AND: ['All of', 'On when every input is on'],
  OR: ['Any of', 'On when at least one input is on'],
  XOR: ['Exclusive or', 'On when an odd number of inputs are on'],
  NOT: ['Invert', 'On when the input is off'],
  LT: ['Less than', 'On when a < b'],
  GT: ['Greater than', 'On when a > b'],
  EQ: ['Equal to', 'On when a = b'],
  ADD: ['Add', 'a + b'],
  SUB: ['Subtract', 'a − b'],
  MUL: ['Multiply', 'a × b'],
  DIV: ['Divide', 'a ÷ b'],
  CLAMP: ['Clamp', 'Keeps a number between low and high'],
  MAP: ['Scale', 'Maps one range onto another'],
  TON: ['On delay', 'Turns on after the input stays on for a while'],
  TOF: ['Off delay', 'Stays on for a while after the input turns off'],
  TP: ['Pulse', 'Gives a fixed-length pulse when the input turns on'],
  CTU: ['Counter', 'Counts input pulses up to a limit'],
  SR: ['Latch', 'Set turns it on, reset turns it off'],
  RISE: ['Turned on', 'One tick when the input turns on'],
  FALL: ['Turned off', 'One tick when the input turns off'],
  HYST: ['Hysteresis', 'On above high, off below low'],
  T_EDGE: ['On pin change', 'Wakes the loop when a pin changes'],
  T_THRESH: ['On threshold', 'Wakes the loop when an analog pin crosses a level'],
  T_TICK: ['Every interval', 'Wakes the loop on a timer'],
  T_BOOT: ['On start', 'Once when the loop starts'],
  CONST: ['Constant', 'A fixed number'],
  PARAM: ['Parameter', 'A number you can change live'],
  REMOTE: ['Remote value', "Another device's pin or event"],
  REMOTE_OK: ['Remote is fresh', 'On while a remote value is up to date'],
  I2C_RD: ['I2C read', 'Reads a register of an I2C chip'],
  I2C_OK: ['I2C read ok', 'On while the last I2C read succeeded'],
  I2C_WR: ['I2C write', 'Writes the input to a register of an I2C chip'],
  I2C_DISP: ['I2C display', 'Shows a number on an I2C LCD or OLED'],
  EMIT_EVT: ['Send event', 'Reports a change as an event'],
  EMIT_TELEM: ['Send telemetry', 'Reports the value as telemetry'],
}

const B = (name: string, optional = false): Port => ({ name, type: 'bool', optional })
const N = (name: string): Port => ({ name, type: 'num' })
const int = (name: string, required = true, range: { min?: number; max?: number } = {}): Field => ({ name, kind: 'int', required, ...range })
const i16 = { min: -32768, max: 32767 }
const pin: Field = { name: 'pin', kind: 'pin', required: true }
const pull: Field = { name: 'pull', kind: 'enum', options: ['none', 'up', 'down'] }
const edge: Field = { name: 'edge', kind: 'enum', options: ['both', 'rise', 'fall'] }
const ms = int('ms', true, { min: 1 })
const hex = (name: string, required: boolean, max: number, min = 0): Field => ({ name, kind: 'hex', required, min, max })
const i2cMode: Field = { name: 'mode', kind: 'enum', options: ['reg', 'raw'] }
const each = (names: string[], group: Group, ins: Port[], out: PortType, fields: Field[] = []): Op[] =>
  names.map((name) => ({ name, title: about[name][0], hint: about[name][1], group, ins, out, fields }))

export const ops: Op[] = [
  ...each(['DIN'], 'Inputs and outputs', [], 'bool', [pin, pull]),
  ...each(['AIN'], 'Inputs and outputs', [], 'num', [pin]),
  ...each(['DOUT'], 'Inputs and outputs', [B('in')], 'bool', [pin, int('fail_safe', false, { min: 0, max: 1 })]),
  ...each(['PWM'], 'Inputs and outputs', [N('duty')], 'num', [pin, int('freq', false, { min: 0 })]),
  ...each(['AND', 'OR', 'XOR'], 'Logic', [B('a'), B('b'), B('c', true)], 'bool'),
  ...each(['NOT'], 'Logic', [B('in')], 'bool'),
  ...each(['LT', 'GT', 'EQ'], 'Compare', [N('a'), N('b')], 'bool'),
  ...each(['ADD', 'SUB', 'MUL', 'DIV'], 'Math', [N('a'), N('b')], 'num'),
  ...each(['CLAMP'], 'Math', [N('in')], 'num', [int('lo'), int('hi')]),
  ...each(['MAP'], 'Math', [N('in')], 'num', ['in_lo', 'in_hi', 'out_lo', 'out_hi'].map((p) => int(p, true, i16))),
  ...each(['TON', 'TOF', 'TP'], 'Timers and state', [B('in')], 'bool', [ms]),
  ...each(['CTU'], 'Timers and state', [B('count'), B('reset', true)], 'num', [int('limit', true, { min: 1 })]),
  ...each(['SR'], 'Timers and state', [B('set'), B('reset')], 'bool'),
  ...each(['RISE', 'FALL'], 'Timers and state', [B('in')], 'bool'),
  ...each(['HYST'], 'Timers and state', [N('in')], 'bool', [int('lo'), int('hi')]),
  ...each(['T_EDGE'], 'Triggers', [], 'bool', [pin, edge, pull]),
  ...each(['T_THRESH'], 'Triggers', [], 'bool', [pin, int('level'), edge]),
  ...each(['T_TICK'], 'Triggers', [], 'bool', [ms]),
  ...each(['T_BOOT'], 'Triggers', [], 'bool'),
  ...each(['CONST'], 'Values', [], 'num', [int('value')]),
  ...each(['PARAM'], 'Values', [], 'num', [{ name: 'name', kind: 'text', required: true }, ...['default', 'min', 'max'].map((p) => int(p, true, i16))]),
  ...each(['REMOTE'], 'Values', [], 'num', [
    { name: 'source', kind: 'source', required: true }, int('fallback', false), { name: 'on_stale', kind: 'enum', options: ['hold', 'fallback'] },
  ]),
  ...each(['REMOTE_OK'], 'Values', [{ name: 'remote', type: 'remote' }], 'bool'),
  ...each(['I2C_RD'], 'I2C', [], 'num', [
    hex('addr', true, 0x77, 0x08), hex('reg', false, 0xff),
    { name: 'format', kind: 'enum', options: ['u8', 's8', 'u16be', 's16be', 'u16le', 's16le'] },
    int('every_ms', false, { min: 10, max: 60000 }), i2cMode,
  ]),
  ...each(['I2C_OK'], 'I2C', [{ name: 'reading', type: 'i2c' }], 'bool'),
  ...each(['I2C_WR'], 'I2C', [N('value')], 'num', [
    hex('addr', true, 0x77, 0x08), hex('reg', false, 0xff), { name: 'format', kind: 'enum', options: ['u8', 'u16be', 'u16le'] }, i2cMode,
  ]),
  ...each(['I2C_DISP'], 'I2C', [N('value')], 'num', [
    { name: 'driver', kind: 'enum', options: ['hd44780', 'ssd1306'] },
    hex('addr', true, 0x77, 0x08),
    int('line', false, { min: 0, max: 7 }),
    { name: 'prefix', kind: 'text', required: false, max: 16 },
    { name: 'backlight', kind: 'enum', options: ['on', 'off'] },
  ]),
  ...each(['EMIT_EVT', 'EMIT_TELEM'], 'Emit', [{ name: 'in', type: 'any' }], 'num', [{ name: 'name', kind: 'text', required: true }]),
]

export const opByName: Record<string, Op> = Object.fromEntries(ops.map((o) => [o.name, o]))

/** titleOf is the opcode's human name, the opcode itself for one the editor does not know. */
export const titleOf = (type: string): string => opByName[type]?.title ?? type

/** pinMode is the profile pin mode a node's pin needs (docs/loop.md §Opcodes, "Pin (p0)"). */
export function pinMode(type: string, params: Params): string {
  if (type === 'AIN' || type === 'T_THRESH') return 'adc'
  if (type === 'DOUT') return 'output'
  if (type === 'PWM') return 'pwm'
  return ({ up: 'input_pullup', down: 'input_pulldown' } as Record<string, string>)[String(params.pull)] ?? 'input'
}
