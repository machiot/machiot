// DS3231: a real-time clock with a temperature sensor. Registers 00-06 hold, in BCD,
// seconds, minutes, hours, weekday (1-7), date, month (bit 7: century) and year.
// 07-0D are the alarms, 0E control, 0F status (bit 7, OSF: the oscillator stopped, so
// the time is not to be trusted), 10 the aging offset, 11-12 the temperature in 0.25 °C.
// The chip keeps no time zone: the dashboard sets and reads it as this browser's local time.

const bcd = (b: number) => (b >> 4) * 10 + (b & 0x0f)
const toBcd = (n: number) => (((n / 10) | 0) << 4) | n % 10
const hex = (b: number) => b.toString(16).toUpperCase().padStart(2, '0')

/** readOps reads every register, 00-12, in one transfer. */
export const readOps = (addr: number) => ({ a: addr, ops: [{ w: '00' }, { r: 19 }] })

/** setOps writes now as the time (24-hour, Monday = weekday 1), then clears OSF; 08 keeps the 32 kHz output on and clears the alarm flags. */
export function setOps(addr: number, now: Date) {
  const regs = [now.getSeconds(), now.getMinutes(), now.getHours(), now.getDay() || 7, now.getDate(), now.getMonth() + 1, now.getFullYear() % 100]
  return { a: addr, ops: [{ w: `00${regs.map((n) => hex(toBcd(n))).join('')}` }, { w: '0F08' }] }
}

export type Rtc = { time: Date; stopped: boolean; celsius: number }

/** decode reads the 19 register bytes a readOps transfer returns. */
export function decode(r: string): Rtc {
  const b = (r.match(/../g) ?? []).map((x) => parseInt(x, 16))
  const h = b[2] & 0x40 ? (bcd(b[2] & 0x1f) % 12) + (b[2] & 0x20 ? 12 : 0) : bcd(b[2] & 0x3f) // 12- or 24-hour mode
  const year = 2000 + bcd(b[6]) + (b[5] & 0x80 ? 100 : 0)
  const time = new Date(year, bcd(b[5] & 0x1f) - 1, bcd(b[4] & 0x3f), h, bcd(b[1] & 0x7f), bcd(b[0] & 0x7f))
  return { time, stopped: !!(b[0x0f] & 0x80), celsius: ((b[0x11] << 24) >> 24) + (b[0x12] >> 6) * 0.25 }
}
