import { expect, it } from 'vitest'
import { setup } from './usbFlash'

// The reset glitches the line: Chrome fails the read with a BreakError and hands out a new readable.
it('keeps reading after a break from the reset', async () => {
  const enc = new TextEncoder()
  const lines = ['setup: send s within 5 s\r\n', 'Wi-Fi name: ', 'Wi-Fi password (empty for open): ', 'Server URL: ',
    'Token: ', 'CA certificate (base64, empty for built-in): ', 'provisioned as dev_01J, restarting\r\n']
  const good = new ReadableStream<Uint8Array>({ start: (c) => lines.forEach((l) => c.enqueue(enc.encode(l))) })
  let readable: ReadableStream<Uint8Array> = new ReadableStream({
    pull: (c) => {
      readable = good // what Chrome does after the error
      c.error(new DOMException('Break received', 'BreakError'))
    },
  })
  const port = {
    open: async () => {},
    close: async () => {},
    setSignals: async () => {},
    get readable() {
      return readable
    },
    writable: new WritableStream<Uint8Array>(),
  } as unknown as SerialPort
  await expect(setup(port, { ssid: 'home', password: '', server: 'https://x', token: 't', ca: '' })).resolves.toBe('dev_01J')
})
