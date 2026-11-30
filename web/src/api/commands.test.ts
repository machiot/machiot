import { expect, it } from 'vitest'
import { pin } from '@/test/mockApi'
import { desired, withDesired } from './commands'

it('marks the pin a command changes as pending, as the server stores it', () => {
  const pins = [pin(2, { mode: 'output', value: 0 }), pin(4, { mode: 'output', value: 1 })]
  expect(withDesired(pins, desired({ name: 'pin.write', args: { p: 2, v: 1 } })!)).toMatchObject([
    { pin: 2, mode: 'output', value: 1, pending: true },
    { pin: 4, pending: false },
  ])
  // A mode change clears the desired value, as pins.SetDesired does.
  expect(withDesired(pins, desired({ name: 'pin.mode', args: { p: 4, m: 'pwm' } })!)?.[1]).toMatchObject({ mode: 'pwm', value: null, pending: true })
  expect(withDesired(pins, desired({ name: 'pwm.set', args: { p: 4, duty: 300 } })!)?.[1]).toMatchObject({ mode: 'pwm', value: 300 })
  expect(desired({ name: 'reboot' })).toBeUndefined()
})
