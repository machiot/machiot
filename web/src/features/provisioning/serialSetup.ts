/** SetupAnswers are what the firmware's serial setup asks for (firmware *_provision.cpp, serialSetup). */
export type SetupAnswers = { ssid: string; password: string; server: string; token: string; ca: string }

/** SetupEvent is what one chunk of board output led to. */
export type SetupEvent = { send: string[]; deviceId?: string; error?: string }

// Prompts end in ": " with no newline; the firmware reads each answer up to '\n'.
const prompts: [string, keyof SetupAnswers, string][] = [
  ['Wi-Fi name: ', 'ssid', 'Wi-Fi name'],
  ['Wi-Fi password (empty for open): ', 'password', 'Wi-Fi password'],
  ['Server URL: ', 'server', 'server URL'],
  ['Token: ', 'token', 'token'],
  ['CA certificate (base64, empty for built-in): ', 'ca', 'server CA'],
]

// Lines that end serial setup without a device: the board falls back to its Wi-Fi portal or restarts.
const failures: [string, string][] = [
  ['Wi-Fi password must be', 'The Wi-Fi password must be empty or 8 to 63 characters.'],
  ['CA certificate invalid', 'The board rejected the server CA.'],
  ['Wi-Fi join failed', 'The board could not join the Wi-Fi network. Check its name and password; ESP boards need 2.4 GHz.'],
  ['provision: http ', 'The server refused the board'],
  // A crash reboots into setup again; stop rather than answer twice and report the second, misleading, failure.
  ['Guru Meditation Error', 'The board crashed during setup. Its output is in the browser console (F12).'],
  ['provisioning failed','The board could not reach the server. Is it on the same network, and does the firewall allow port 8443?'],
]

/**
 * setupDriver answers the board's serial setup prompts. feed it the decoded
 * serial output as it arrives; it returns what to write back and, at the end,
 * the device ID or an error.
 */
export function setupDriver(answers: SetupAnswers): (chunk: string) => SetupEvent {
  let buf = ''
  let asked = ''
  return (chunk) => {
    const ev: SetupEvent = { send: [] }
    buf += chunk
    let nl: number
    while ((nl = buf.indexOf('\n')) >= 0) {
      const line = buf.slice(0, nl).replace(/\r$/, '')
      buf = buf.slice(nl + 1)
      if (line.startsWith('setup: send s')) ev.send.push('s\n')
      const id = /provisioned as (\S+), restarting/.exec(line)
      if (id) ev.deviceId = id[1]
      if (line === 'invalid, try again' || line === 'too long') ev.error ??= `The board rejected the ${asked}.`
      for (const [text, why] of failures) {
        if (line.startsWith(text)) ev.error ??= text === 'provision: http ' ? `${why} (${line}).` : why
      }
    }
    for (const [text, key, label] of prompts) {
      if (buf.endsWith(text)) {
        ev.send.push(answers[key] + '\n')
        asked = label
        buf = ''
      }
    }
    if (buf.length > 4096) buf = buf.slice(-256) // boot noise without newlines
    return ev
  }
}
