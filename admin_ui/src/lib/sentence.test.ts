import { expect, it } from 'vitest'
import { withFullStop } from './sentence'

it('gives its full stop to what another program said, once', () => {
  expect(withFullStop('connect: no such file or directory')).toBe('connect: no such file or directory.')
  expect(withFullStop('The run is not known.')).toBe('The run is not known.')
  expect(withFullStop('Reading…\n')).toBe('Reading…')
  expect(withFullStop('')).toBe('')
})
