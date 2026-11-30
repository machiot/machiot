import { expect, it } from 'vitest'
import { eventLabel } from './audit'

it('labels the I2C stream audit kind', () => {
  expect(eventLabel('i2c_stream_set')).toBe('I2C stream set')
})
