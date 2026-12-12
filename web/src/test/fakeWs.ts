import { vi } from 'vitest'

export const sockets: FakeWebSocket[] = []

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
