import { expect, test } from 'vitest'
import { duration, device, pasteName, size, trashExpiry } from './format.ts'

test('sizes', () => {
  expect(size(0)).toBe('0 B')
  expect(size(999)).toBe('999 B')
  expect(size(1000)).toBe('1.0 KB')
  expect(size(9_960)).toBe('10 KB')
  expect(size(999_600)).toBe('1.0 MB')
  expect(size(100_000_000)).toBe('100 MB')
  expect(size(2_340_000_000)).toBe('2.3 GB')
})

test('trash lasts 30 days', () => {
  expect(trashExpiry('2026-12-22T12:00:00Z')).toBe('2027-01-21T12:00:00.000Z')
})

test('devices', () => {
  expect(
    device(
      'Mozilla/5.0 (iPhone; CPU iPhone OS 26_0 like Mac OS X) AppleWebKit/605 Version/26.0 Mobile/15E148 Safari/604.1',
    ),
  ).toBe('Safari on iPhone')
  expect(
    device(
      'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537 Chrome/150.0 Safari/537',
    ),
  ).toBe('Chrome on Mac')
  expect(device('curl/8')).toBe('Unknown device')
})

test('paste names', () => {
  expect(pasteName('\n  Shopping list\nmilk')).toBe('Shopping list.txt')
  expect(pasteName('https://example.test/a\tb')).toBe('https: example.test a b.txt')
  expect(pasteName('/')).toBe('Paste.txt')
  expect(pasteName('😀'.repeat(80))).toBe(`${'😀'.repeat(60)}.txt`)
})

test('durations', () => {
  expect([86400, 172800, 5400, 61].map(duration)).toEqual([
    '1 day',
    '2 days',
    '90 minutes',
    '61 seconds',
  ])
})
