import { setupDriver, type SetupAnswers } from './serialSetup'

export const canFlash = typeof navigator !== 'undefined' && 'serial' in navigator

const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms))

export async function flashAndSetup(
  port: SerialPort,
  mcu: string,
  image: Uint8Array,
  answers: SetupAnswers,
  status: (message: string, percent?: number) => void,
): Promise<string> {
  status('Connecting to the board…')
  const { ESPLoader, Transport } = await import('esptool-js')
  const transport = new Transport(port)
  // ponytail: 460800 baud; some cheap cables need 115200, add a setting if they show up.
  const loader = new ESPLoader({ transport, baudrate: 460800 })
  try {
    await loader.main()
    if (loader.chip.CHIP_NAME.toLowerCase() !== mcu) {
      throw new Error(`This board is an ${loader.chip.CHIP_NAME}, not an ${mcu.toUpperCase()}. Pick the matching board.`)
    }
    status('Erasing and writing the firmware…', 0)
    await loader.writeFlash({
      fileArray: [{ data: image, address: 0 }],
      flashMode: 'keep', flashFreq: 'keep', flashSize: 'keep',
      eraseAll: true, compress: true,
      reportProgress: (_i, written, total) => status('Erasing and writing the firmware…', Math.round((written / total) * 100)),
    })
  } finally {
    await transport.disconnect()
  }
  status('Restarting the board and sending the Wi-Fi and server settings…')
  return setup(port, answers)
}

const recoverable = new Set(['BreakError', 'FramingError', 'ParityError', 'BufferOverrunError'])

export async function setup(port: SerialPort, answers: SetupAnswers): Promise<string> {
  await port.open({ baudRate: 115200 })
  let reader = port.readable!.getReader()
  const writer = port.writable!.getWriter()
  const feed = setupDriver(answers)
  const decoder = new TextDecoder()
  let seen = ''
  const timer = setTimeout(() => void reader.cancel(), 120_000)
  try {
    await port.setSignals({ dataTerminalReady: false, requestToSend: true })
    await sleep(100)
    // Both lines every time: on Windows an RTS-only change may never reach the adapter (esptool-js works around
    // the same), which leaves EN low and the board silent in reset.
    await port.setSignals({ dataTerminalReady: false, requestToSend: false })
    for (;;) {
      let chunk: ReadableStreamReadResult<Uint8Array>
      try {
        chunk = await reader.read()
      } catch (e) {
        if (!(e instanceof DOMException && recoverable.has(e.name)) || !port.readable) throw e
        reader.releaseLock()
        reader = port.readable.getReader()
        continue
      }
      const { value, done } = chunk
      if (done) throw new Error('The board stopped answering. Unplug it, plug it back in and try again.')
      const text = decoder.decode(value, { stream: true })
      // Keep the head: an ESP8266 crash dump runs on for tens of KB after the line that names the crash.
      if (seen.length < 16_000) seen += text
      const ev = feed(text)
      for (const s of ev.send) await writer.write(new TextEncoder().encode(s))
      if (ev.error) throw new Error(ev.error)
      if (ev.deviceId) return ev.deviceId
    }
  } catch (e) {
    console.error('serial setup failed; board output:\n' + seen)
    throw e
  } finally {
    clearTimeout(timer)
    reader.releaseLock()
    writer.releaseLock()
    await port.close().catch(() => {})
  }
}
