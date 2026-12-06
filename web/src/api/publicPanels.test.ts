import { QueryClient } from '@tanstack/react-query'
import { expect, it } from 'vitest'
import { json, mockApi } from '@/test/mockApi'
import { ApiError } from './client'
import { actWidget, publicLiveURL, publicPanelQuery, unlockPanel } from './publicPanels'

it('reads, unlocks and acts on a public panel by token', async () => {
  const calls = mockApi({
    'GET /api/v1/public/panels/TOK': () => json(200, { name: 'G', locked: true, widgets: [] }),
    'POST /api/v1/public/panels/TOK/unlock': () => json(401, { code: 'wrong_password', message: 'Wrong password' }),
    'POST /api/v1/public/panels/TOK/widgets/s/act': () => json(200, { failed: [] }),
  })
  const qc = new QueryClient()
  expect(await qc.fetchQuery(publicPanelQuery('TOK'))).toEqual({ name: 'G', locked: true, widgets: [] })
  await expect(unlockPanel('TOK', 'nope')).rejects.toEqual(new ApiError(401, 'wrong_password', 'Wrong password'))
  expect(await actWidget('TOK', 's', { value: 1 })).toEqual({ failed: [] })
  expect(await calls.at(-1)!.json()).toEqual({ value: 1 })
  expect(publicLiveURL('TOK')).toBe(`ws://${location.host}/api/v1/public/panels/TOK/live`)
})
