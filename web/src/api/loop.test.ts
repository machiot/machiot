import { expect, it } from 'vitest'
import { fromGraph, toGraph } from '@/features/loop/graph'
import { doorLamp, json, loopOf, mockApi } from '@/test/mockApi'
import { putLoop } from './loop'

it('sends the canvas graph as the PUT body, and dry_run=1 on a dry run', async () => {
  const calls = mockApi({ 'PUT /api/v1/devices/d1/loop': async (req) => json(200, loopOf(await req.json())) })
  const { nodes, edges } = fromGraph(doorLamp)
  const saved = await putLoop('d1', toGraph(nodes, edges))
  await putLoop('d1', doorLamp, true)
  expect(await calls[0].json()).toEqual(doorLamp)
  expect(saved.graph).toEqual(doorLamp)
  expect(new URL(calls[0].url).search).toBe('')
  expect(new URL(calls[1].url).searchParams.get('dry_run')).toBe('1')
})
