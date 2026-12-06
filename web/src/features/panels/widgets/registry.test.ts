import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { expect, it } from 'vitest'
import { specs } from './registry'

it('matches the server registry (widgets.json)', () => {
  const server = JSON.parse(readFileSync(resolve(import.meta.dirname, '../../../../../server/internal/panels/widgets.json'), 'utf8'))
  const ours = Object.fromEntries(
    Object.entries(specs).map(([t, s]) => [t, { kind: s.kind, sources: s.sources, min: s.min, max: s.max, size: s.size, minSize: s.minSize }]),
  )
  expect(ours).toEqual(server)
})
