import { describe, expect, it } from 'vitest'
import { setupDriver } from './serialSetup'

const answers = { ssid: 'home', password: 'secret123', server: 'https://192.168.1.5:8443', token: 'tok', ca: 'Q0E=' }

describe('setupDriver', () => {
  it('answers every prompt, also split across chunks, and reports the device', () => {
    const feed = setupDriver(answers)
    const sent: string[] = []
    const out = [
      // the ESP8266 ROM's 74880-baud boot text, read at 115200: garbage with no newline before the prompt
      'rl\u0000l�r\u0002$\u0012�n\f\fsetup: send s within 5 s for serial setup; otherwise the Wi-Fi portal starts\r\n',
      'Wi-Fi na', 'me: ', 'ok\r\nWi-Fi password (empty for open): ', 'ok\r\nServer URL: ',
      'ok\r\nToken: ', 'ok\r\nCA certificate (base64, empty for built-in): ',
      'ok\r\nWi-Fi connected\r\nprovisioned as dev_01J, restarting\r\n',
    ]
    let id: string | undefined
    for (const c of out) {
      const ev = feed(c)
      sent.push(...ev.send)
      expect(ev.error).toBeUndefined()
      id ??= ev.deviceId
    }
    expect(sent).toEqual(['s\n', 'home\n', 'secret123\n', 'https://192.168.1.5:8443\n', 'tok\n', 'Q0E=\n'])
    expect(id).toBe('dev_01J')
  })

  it('stops on a rejected answer instead of sending it again', () => {
    const feed = setupDriver(answers)
    feed('Token: ')
    expect(feed('invalid, try again\r\nToken: ').error).toBe('The board rejected the token.')
  })

  it('stops on a crash instead of answering the rebooted board', () => {
    const feed = setupDriver(answers)
    expect(feed('Wi-Fi connected\r\nGuru Meditation Error: Core  1 panic\'ed\r\n').error).toContain('crashed')
  })

  it('reports a provisioning failure', () => {
    const feed = setupDriver(answers)
    expect(feed('Wi-Fi connected\r\nprovision: http 401\r\n').error).toContain('http 401')
  })
})
