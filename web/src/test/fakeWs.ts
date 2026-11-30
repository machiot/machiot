import { vi } from 'vitest'

/** sockets holds every FakeWebSocket the current test created, oldest first. */
export const sockets: FakeWebSocket[] = []

/** FakeWebSocket records the URL; the test drives open, messages and close. */
export class FakeWebSocket {
  onopen: ((e: Event) => void) | null = null
  onmessage: ((e: MessageEvent) => void) | null = null
  onclose: ((e: CloseEvent) => void) | null = null
  closed = false
  constructor(readonly url: string) {
    sockets.push(this)
  }
  close() {
    this.closed = true
  }
  open() {
    this.onopen?.(new Event('open'))
  }
  emit(event: unknown) {
    this.onmessage?.(new MessageEvent('message', { data: JSON.stringify(event) }))
  }
  drop(code: number) {
    this.onclose?.(new CloseEvent('close', { code }))
  }
}

export function stubLive() {
  sockets.length = 0
  vi.stubGlobal('WebSocket', FakeWebSocket)
}
