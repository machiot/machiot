import { font } from './font'

export const W = 128
export const H = 64
const question = font['?'.charCodeAt(0) - 0x20]

/**
 * bitmap lays out lines as ssd1306.Render does: line i on page i (rows 8i to 8i+7), glyph j at
 * columns 6j to 6j+4, at most 8 lines of 21 characters. A character outside 0x20-0x7E draws '?'.
 * Index y*W+x, 1 = lit.
 */
export function bitmap(lines: string[]): Uint8Array {
  const px = new Uint8Array(W * H)
  lines.slice(0, 8).forEach((line, i) =>
    Array.from(line)
      .slice(0, 21)
      .forEach((ch, j) => {
        const c = ch.codePointAt(0) ?? 0
        const g = c >= 0x20 && c <= 0x7e ? font[c - 0x20] : question
        g.forEach((col, k) => {
          for (let r = 0; r < 8; r++) if ((col >> r) & 1) px[(8 * i + r) * W + 6 * j + k] = 1
        })
      }),
  )
  return px
}

/** path is an SVG path with one 1×1 square per lit pixel. */
export function path(px: Uint8Array): string {
  let d = ''
  px.forEach((on, n) => {
    if (on) d += `M${n % W} ${Math.floor(n / W)}h1v1h-1z`
  })
  return d
}
