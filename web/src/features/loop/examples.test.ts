import { expect, it } from 'vitest'
import { boards, type Board } from '@/api/boards'
import { exampleFor, examples, pinPicker } from './examples'
import { loopFile, parseLoopFile } from './graph'
import { missingInputs } from './issues'
import { opByName, ops, pinMode } from './ops'

// The server compiles each of these too; a pin or param it would refuse is caught here only by its mode.
it('builds every example on every loop board, fully wired, on distinct pins that allow the mode', () => {
  for (const board of boards.filter((b) => b.caps.includes('loop'))) {
    for (const ex of examples) {
      const g = exampleFor(ex, board)
      expect(g, `${ex.id} on ${board.id}`).toBeDefined()
      expect(missingInputs(g!)).toEqual([])
      expect(parseLoopFile(JSON.stringify(loopFile(g!, board.id))).graph).toEqual(g) // its export imports again
      const pins = g!.nodes.filter((n) => n.params?.pin !== undefined)
      expect(new Set(pins.map((n) => n.params!.pin)).size).toBe(pins.length)
      for (const n of g!.nodes) {
        expect(opByName[n.type], n.type).toBeDefined()
        if (n.params?.pin === undefined) continue
        const pin = board.pins.find((p) => p.p === n.params!.pin)!
        expect(pin.modes, `${ex.id} ${n.id} on ${board.id}`).toContain(pinMode(n.type, n.params))
      }
      if (ex.i2c) { // Validate refuses a pin node on the bus pins in a loop with I2C nodes
        const bus = [board.i2c!.pins[0].sda, board.i2c!.pins[0].scl]
        expect(pins.filter((n) => bus.includes(n.params!.pin as number)), `${ex.id} on ${board.id}`).toEqual([])
      }
    }
  }
})

it('prefers the onboard LED and plain pins, and gives up when the board runs out', () => {
  const board: Board = {
    id: 'b', name: 'B', caps: ['loop'], adc: { bits: 10, max: 1023 },
    pins: [
      { p: 0, label: 'GPIO0 (boot strap)', modes: ['output'] },
      { p: 2, label: 'GPIO2 (LED)', modes: ['output'] },
      { p: 5, label: 'GPIO5', modes: ['output'] },
      { p: 6, label: 'GPIO6', reserved: 'flash', modes: ['output'] },
    ],
  }
  const pick = pinPicker(board)
  expect([pick('led'), pick('out'), pick('out'), pick('out')]).toEqual([2, 5, 0, undefined])
  expect(exampleFor(examples.find((e) => e.id === 'fan')!, board)).toBeUndefined() // no adc pin
})

it('skips an I2C example on a board without a bus', () => {
  const board: Board = { id: 'b', name: 'B', caps: ['loop'], adc: { bits: 10, max: 1023 }, pins: [{ p: 5, label: 'GPIO5', modes: ['output'] }] }
  expect(exampleFor(examples.find((e) => e.id === 'ads1115')!, board)).toBeUndefined()
})

it('covers every node type in at least one example', () => {
  const board = boards.find((b) => b.id === 'esp32-devkit')!
  const used = new Set(examples.flatMap((ex) => exampleFor(ex, board)!.nodes.map((n) => n.type)))
  expect(ops.map((o) => o.name).filter((t) => !used.has(t))).toEqual([])
})
