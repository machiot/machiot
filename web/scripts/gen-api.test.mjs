// @vitest-environment node
import { readFileSync } from 'node:fs'
import { expect, it } from 'vitest'
import { generate, out } from './gen-api.mjs'

it('src/api/schema.d.ts matches openapi.json (fix: npm run gen:api)', async () => {
  const committed = readFileSync(out, 'utf8').replaceAll('\r', '')
  expect(committed).toBe((await generate()).replaceAll('\r', ''))
}, 30_000)
