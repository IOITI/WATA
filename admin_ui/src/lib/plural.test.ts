import { expect, it } from 'vitest'
import { plural } from './plural'

it('writes a count with its noun', () => {
  expect([0, 1, 1234].map((count) => plural(count, 'trade'))).toEqual(['0 trades', '1 trade', '1,234 trades'])
  expect(plural(2, 'loss', 'losses')).toBe('2 losses')
})
