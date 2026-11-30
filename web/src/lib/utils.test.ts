import { expect, it } from 'vitest'
import { cn } from './utils'

it('merges Tailwind classes, last one wins', () => {
  expect(cn('px-2 text-sm', false && 'hidden', 'px-4')).toBe('text-sm px-4')
})
