import '@testing-library/jest-dom/vitest'
import { cleanup } from '@testing-library/react'
import { afterEach, beforeEach, vi } from 'vitest'
import { stubLive } from './fakeWs'

// jsdom has no matchMedia; the sidebar asks it whether the screen is mobile (here: never).
if (typeof window !== 'undefined') window.matchMedia ??= (query: string) =>
  ({ matches: false, media: query, onchange: null, addEventListener() {}, removeEventListener() {}, addListener() {}, removeListener() {}, dispatchEvent: () => false }) as MediaQueryList

// jsdom has no PointerEvent; Base UI controls (checkbox, switch) dispatch one on click.
if (typeof window !== 'undefined' && !window.PointerEvent)
  window.PointerEvent = class extends MouseEvent { pointerType = 'mouse' } as unknown as typeof PointerEvent

// jsdom has no Element.getAnimations; the shell's scroll area calls it when its hide timer fires.
if (typeof Element !== 'undefined') Element.prototype.getAnimations ??= () => []

// No test opens a real socket; AppShell's useLive gets a FakeWebSocket.
beforeEach(stubLive)

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})
