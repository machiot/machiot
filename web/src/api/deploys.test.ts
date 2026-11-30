import { expect, it } from 'vitest'
import { deployOf } from '@/test/mockApi'
import { conflicts, defaultRecipe, emitsTelem, loopRecipe, presetOf, presets, type Recipe } from './deploys'

const r = (x: Partial<Recipe> = {}): Recipe => ({ board: 'esp32-devkit', transport: 'mqtt', ...presets.standard, accept_build_key: true, ...x })

it('names the preset a recipe matches, whatever the feature order', () => {
  expect(presetOf(r())).toBe('standard')
  expect(presetOf(r({ features: ['i2c', 'taskman', 'telem', 'pins'] }))).toBe('standard')
  expect(presetOf(r(presets.minimal))).toBe('minimal')
  expect(presetOf(r({ features: ['pins'], log: 1 }))).toBe('custom')
})

it('refuses pins in a loop build', () => {
  expect(conflicts(r(), false)).toEqual([])
  expect(conflicts(r(), true)).toEqual(['Pins and a loop cannot share a build: the loop owns the pins.'])
  expect(conflicts(loopRecipe(r()), true)).toEqual([])
  expect(loopRecipe(r()).features).toEqual(['telem', 'taskman', 'i2c'])
})

it('refuses a loop that emits telemetry into a build with telem off', () => {
  const noTelem = r({ features: ['taskman'] })
  expect(conflicts(noTelem, true, true)).toEqual(['The loop sends telemetry, so the build needs Telemetry on.'])
  expect(conflicts(noTelem, true, false)).toEqual([])
  expect(conflicts(noTelem, false, true)).toEqual([])
  expect(conflicts(loopRecipe(r()), true, true)).toEqual([])
  expect(emitsTelem({ nodes: [{ type: 'EMIT_EVT' }] })).toBe(false)
  expect(emitsTelem({ nodes: [{ type: 'EMIT_TELEM' }] })).toBe(true)
})

it('starts from the last deploy, else standard over MQTT with the build key', () => {
  expect(defaultRecipe('esp32-devkit', null)).toEqual(r())
  const last = deployOf({ recipe: r({ transport: 'ws', features: ['telem'], log: 0 }) })
  expect(defaultRecipe('esp32-devkit', last)).toEqual(last.recipe)
})
