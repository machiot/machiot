import '@testing-library/jest-dom/vitest'
import { cleanup } from '@testing-library/react'
import { afterEach, beforeEach, vi } from 'vitest'
import { stubLive } from './fakeWs'

if (typeof window !== 'undefined') window.matchMedia ??= (query: string) =>
  ({ matches: false, media: query, onchange: null, addEventListener() {}, removeEventListener() {}, addListener() {}, removeListener() {}, dispatchEvent: () => false }) as MediaQueryList

if (typeof window !== 'undefined' && !window.PointerEvent)
  window.PointerEvent = class extends MouseEvent { pointerType = 'mouse' } as unknown as typeof PointerEvent

if (typeof Element !== 'undefined') Element.prototype.getAnimations ??= () => []

beforeEach(stubLive)

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})
