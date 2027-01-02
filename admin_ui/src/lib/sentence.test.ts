import { expect, it } from 'vitest'
import { capital, withFullStop } from './sentence'

it('gives its capital to what begins a line', () => {
  expect(capital('the US market closes early')).toBe('The US market closes early')
  expect(capital('')).toBe('')
})

it('gives its full stop to what another program said, once', () => {
  expect(withFullStop('connect: no such file or directory')).toBe('connect: no such file or directory.')
  expect(withFullStop('The run is not known.')).toBe('The run is not known.')
  expect(withFullStop('Reading…\n')).toBe('Reading…')
  expect(withFullStop('')).toBe('')
})
