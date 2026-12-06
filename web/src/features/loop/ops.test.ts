import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { expect, it } from 'vitest'
import { groups, opByName, ops, pinMode } from './ops'

type SpecOp = { name: string; in: number; opt: number; pin: string }
// import.meta.url is not a file: URL under the jsdom test environment, so resolve from the web/ cwd (npm test runs there).
const spec = JSON.parse(readFileSync(resolve(process.cwd(), '..', 'spec/loop/opcodes.json'), 'utf8')) as { ops: SpecOp[] }

it('has one entry per opcode of spec/loop/opcodes.json, with its inputs and pin', () => {
  expect(ops.map((o) => o.name).sort()).toEqual(spec.ops.map((o) => o.name).sort())
  for (const s of spec.ops) {
    const o = opByName[s.name]
    expect(o.ins.length, s.name).toBe(s.in + s.opt)
    expect(o.ins.filter((p) => p.optional).length, s.name).toBe(s.opt)
    expect(o.fields.some((f) => f.kind === 'pin'), s.name).toBe(s.pin !== '')
  }
})

it('fills every palette group', () => {
  expect(groups.filter((g) => !ops.some((o) => o.group === g))).toEqual([])
  expect(ops.filter((o) => o.group === 'Logic').map((o) => o.name)).toEqual(['AND', 'OR', 'XOR', 'NOT'])
})

it('names the pin mode each pin node needs', () => {
  expect(pinMode('DIN', {})).toBe('input')
  expect(pinMode('DIN', { pull: 'up' })).toBe('input_pullup')
  expect(pinMode('T_EDGE', { pull: 'down' })).toBe('input_pulldown')
  expect(pinMode('AIN', {})).toBe('adc')
  expect(pinMode('T_THRESH', {})).toBe('adc')
  expect(pinMode('DOUT', {})).toBe('output')
  expect(pinMode('PWM', {})).toBe('pwm')
})

it('describes the I2C nodes as docs/loop.md §Graph names their params', () => {
  expect(ops.filter((o) => o.group === 'I2C').map((o) => o.name)).toEqual(['I2C_RD', 'I2C_OK', 'I2C_WR', 'I2C_DISP'])
  expect(opByName.I2C_RD.fields.map((f) => [f.name, f.kind])).toEqual([
    ['addr', 'hex'], ['reg', 'hex'], ['format', 'enum'], ['every_ms', 'int'], ['mode', 'enum'],
  ])
  expect(opByName.I2C_RD.fields[2].options).toEqual(['u8', 's8', 'u16be', 's16be', 'u16le', 's16le'])
  expect(opByName.I2C_WR.fields.find((f) => f.name === 'format')!.options).toEqual(['u8', 'u16be', 'u16le'])
  expect(opByName.I2C_OK.ins).toEqual([{ name: 'reading', type: 'i2c' }])
  expect(opByName.I2C_DISP.fields.map((f) => [f.name, f.kind])).toEqual([
    ['driver', 'enum'], ['addr', 'hex'], ['line', 'int'], ['prefix', 'text'], ['backlight', 'enum'],
  ])
  expect(opByName.I2C_DISP.fields[0].options).toEqual(['hd44780', 'ssd1306'])
})
