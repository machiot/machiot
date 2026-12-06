import { act, renderHook } from '@testing-library/react'
import { expect, it } from 'vitest'
import { useDraft } from './useDraft'

const panel = { id: 'p1', name: 'P', icon: '', position: 0, version: 1, updated_by: '', updated_at: '', public: false, public_controls: false,
  doc: { widgets: [{ id: 'w1', type: 'text' as const, title: 'A', layout: { x: 0, y: 0, w: 12, h: 2 }, targets: [] }] } }

it('adds at the first free place, edits, duplicates, sizes and tracks dirty', () => {
  const { result } = renderHook(() => useDraft(panel))
  expect(result.current.dirty).toBe(false)
  let id = ''
  act(() => { id = result.current.add('switch') })
  expect(id).toBe('w2')
  expect(result.current.draft.doc.widgets[1].layout).toEqual({ x: 0, y: 2, w: 3, h: 2 })
  expect(result.current.dirty).toBe(true)
  act(() => result.current.size('w2', 'Wide'))
  expect(result.current.draft.doc.widgets[1].layout.w).toBe(12)
  act(() => result.current.move('w2', 1, 0))
  expect(result.current.draft.doc.widgets[1].layout.x).toBe(0) // wide cannot move right
  act(() => result.current.duplicate('w1'))
  expect(result.current.draft.doc.widgets.map((w) => w.id)).toEqual(['w1', 'w2', 'w3'])
  act(() => result.current.remove('w3'))
  act(() => result.current.reset(panel))
  expect(result.current.dirty).toBe(false)
})
