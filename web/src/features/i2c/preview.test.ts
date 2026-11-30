import { expect, it } from 'vitest'
import { font } from './font'
import { bitmap, H, path, W } from './preview'

const glyph = (ch: string) => font[ch.charCodeAt(0) - 0x20]
const lit = (px: Uint8Array, x: number, y: number) => px[y * W + x] === 1
const ones = (g: readonly number[]) => g.reduce((n, col) => n + col.toString(2).split('1').length - 1, 0)

it('holds 95 glyphs of five columns, blank for a space', () => {
  expect(font).toHaveLength(95)
  expect(font.every((g) => g.length === 5)).toBe(true)
  expect(glyph(' ')).toEqual([0, 0, 0, 0, 0])
})

it('draws glyph j of line i at columns 6j to 6j+4 of page i', () => {
  const px = bitmap(['', ' A'])
  expect(px).toHaveLength(W * H)
  for (let k = 0; k < 6; k++)
    for (let r = 0; r < 8; r++) expect(lit(px, 6 + k, 8 + r)).toBe(k < 5 && ((glyph('A')[k] >> r) & 1) === 1)
  expect(px.reduce((n, v) => n + v, 0)).toBe(ones(glyph('A')))
})

it('draws ? for a character outside printable ASCII', () => {
  expect(bitmap(['é😀'])).toEqual(bitmap(['??']))
  expect(bitmap(['?']).some((v) => v === 1)).toBe(true)
})

it('draws nothing for blank lines', () => {
  expect(bitmap(Array<string>(8).fill('')).every((v) => v === 0)).toBe(true)
  expect(path(bitmap([]))).toBe('')
})

it('turns each lit pixel into a 1x1 square', () => {
  const px = new Uint8Array(W * H)
  px[1 * W + 2] = 1
  px[63 * W + 127] = 1
  expect(path(px)).toBe('M2 1h1v1h-1zM127 63h1v1h-1z')
})
