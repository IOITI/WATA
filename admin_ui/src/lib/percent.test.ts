import { expect, test } from 'vitest'

import { finePrice, typedPercent, withUnit } from './percent'

test('a percentage is written as it was typed, without a space', () => {
  expect([50, 0.5, 33.33, 33.3333, 0, -15].map((value) => typedPercent(value))).toEqual(['50%', '0.5%', '33.33%', '33.33%', '0%', '−15%'])
  expect(typedPercent(2.5, true)).toBe('+2.5%')
  expect(typedPercent(-15, true)).toBe('−15%')
})

test('a unit stands apart from its value, a percentage does not', () => {
  expect(withUnit(-10, '%')).toBe('-10%')
  expect(withUnit(25, '% of the ask')).toBe('25% of the ask')
  expect(withUnit('24', 'points')).toBe('24 points')
  expect(withUnit(1000, '€')).toBe('€1000')
  expect(withUnit(-2.5, '€')).toBe('−€2.5')
  expect(finePrice(0.0034)).toBe('€0.003')
})
