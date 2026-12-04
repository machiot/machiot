import { setupDriver, type SetupAnswers } from './serialSetup'

/** canFlash: this browser has Web Serial (Chrome, Edge, Opera) and the page is a secure origin. */
export const canFlash = typeof navigator !== 'undefined' && 'serial' in navigator

const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms))

/**
 * flashAndSetup writes image at offset 0 (erasing the whole flash), restarts
 * the board and answers its serial setup. It resolves with the device ID.
 * mcu is the board profile's ("esp32", "esp8266"); another chip is refused.
 */
export async function flashAndSetup(
  port: SerialPort,
  mcu: string,
  image: Uint8Array,
  answers: SetupAnswers,
  status: (message: string, percent?: number) => void,
): Promise<string> {
  status('Connecting to the board…')
  const { ESPLoader, Transport } = await import('esptool-js') // loaded only by those who flash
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
      flashMode: 'keep', flashFreq: 'keep', flashSize: 'keep', // the image's own header
      eraseAll: true, compress: true,
      reportProgress: (_i, written, total) => status('Erasing and writing the firmware…', Math.round((written / total) * 100)),
    })
  } finally {
    await transport.disconnect()
  }
  status('Restarting the board and sending the Wi-Fi and server settings…')
  return setup(port, answers)
}

// Read errors Web Serial recovers from: it hands out a new port.readable after them. Resetting the board
// glitches the line, which USB-serial chips (CP210x, CH340) report as a break.
const recoverable = new Set(['BreakError', 'FramingError', 'ParityError', 'BufferOverrunError'])

export async function setup(port: SerialPort, answers: SetupAnswers): Promise<string> {
  await port.open({ baudRate: 115200 })
  let reader = port.readable!.getReader()
  const writer = port.writable!.getWriter()
  const feed = setupDriver(answers)
  const decoder = new TextDecoder()
  let seen = '' // the board's output, logged when setup fails; it never echoes the answers
  // Wi-Fi join (up to 20 s) and the provisioning request fit well inside this.
  const timer = setTimeout(() => void reader.cancel(), 120_000)
  try {
    // Reset into the app (EN low via RTS, GPIO0 high via DTR), so the board's setup window starts now.
    await port.setSignals({ dataTerminalReady: false, requestToSend: true })
    await sleep(100)
    await port.setSignals({ requestToSend: false })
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
      seen = (seen + text).slice(-4000)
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
