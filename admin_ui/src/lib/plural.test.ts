import { expect, it } from 'vitest'
import { counted, plural } from './plural'

it('writes a count with its noun', () => {
  expect([0, 1, 1234].map((count) => plural(count, 'trade'))).toEqual(['0 trades', '1 trade', '1,234 trades'])
  expect(plural(2, 'loss', 'losses')).toBe('2 losses')
})

it('writes the counts of what a service says of itself', () => {
  expect(counted('3 rule(s) on')).toBe('3 rules on')
  expect(counted('Closed 1 position(s). Errors: 0')).toBe('Closed 1 position. Errors: 0')
  expect(counted('closed 0 short position(s) the signal turned against')).toBe('closed 0 short positions the signal turned against')
  expect(counted('2/2 turbos cached, 1 stale')).toBe('2/2 turbos cached, 1 stale')
})
