import { expect, it } from 'vitest'
import { dump, readAllOps, readOps, textHex, writeOps } from './at24c32'

it('reads the whole chip in eight transfers of 512 bytes, each read at its own address', () => {
  const all = readAllOps(0x57)
  expect(all.map((x) => x.ops[0])).toEqual(['0000', '0200', '0400', '0600', '0800', '0A00', '0C00', '0E00'].map((w) => ({ w })))
  expect(all[1].ops).toEqual([{ w: '0200' }, { r: 128 }, { w: '0280' }, { r: 128 }, { w: '0300' }, { r: 128 }, { w: '0380' }, { r: 128 }])
  for (const x of all) expect(x.ops.reduce((n, o) => n + ('r' in o ? (o.r ?? 0) : 0), 0)).toBe(512)
})

it('reads from a two-byte address', () => {
  expect(readOps(0x57, 0x123, 8)).toEqual({ a: 0x57, ops: [{ w: '0123' }, { r: 8 }] })
})

it('writes within one page and refuses to cross it or the end', () => {
  expect(writeOps(0x57, 0, '4849')).toEqual({ a: 0x57, ops: [{ w: '00004849' }] })
  expect(writeOps(0x57, 0x1e, '4849')).toEqual({ a: 0x57, ops: [{ w: '001E4849' }] })
  expect(writeOps(0x57, 0x1f, '4849')).toMatch(/at most 1 bytes from 001F/)
  expect(writeOps(0x57, 0xfff, '4849')).toMatch(/ends at 0FFF/)
  expect(writeOps(0x57, 0, '')).toBe('Nothing to write.')
})

it('turns text into bytes and bytes into rows', () => {
  expect(textHex('HI')).toBe('4849')
  expect(dump(0x10, '48' + 'FF'.repeat(16))).toEqual([`0010  48 ${'FF '.repeat(14)}FF |H...............|`, '0020  FF |.|'])
})
