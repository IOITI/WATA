import { describe, expect, it } from 'vitest'
import { asPagesWrite, capital, withFullStop } from './sentence'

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

describe('what a service says of itself', () => {
  it('has its counts with their noun', () => {
    expect(asPagesWrite('3 rule(s) on')).toBe('3 rules on')
    expect(asPagesWrite('Closed 1 position(s). Errors: 0')).toBe('Closed 1 position. Errors: 0')
    expect(asPagesWrite('closed 0 short position(s) the signal turned against')).toBe('closed 0 short positions the signal turned against')
    expect(asPagesWrite('2/2 turbos cached, 1 stale')).toBe('2/2 turbos cached, 1 stale')
  })

  it('has its percentages without a space', () => {
    expect(asPagesWrite('75.9 GB free of 96.0 GB (79.1 %); 240 days to go')).toBe('75.9 GB free of 96.0 GB (79.1%); 240 days to go')
  })

  it('has its days as the pages say them, and the name of a file as it is', () => {
    expect(asPagesWrite('Started 2026-12-17 15:12:02 (from its log)')).toBe('Started 17 Dec 2026, 15:12:02 (from its log)')
    expect(asPagesWrite('Known until 2028-12-31')).toBe('Known until 31 Dec 2028')
    expect(asPagesWrite('Nothing since 2028-12-31.')).toBe('Nothing since 31 Dec 2028.')
    expect(asPagesWrite('wata-2026-12-16.dump, 2026-12-16.dump')).toBe('wata-2026-12-16.dump, 2026-12-16.dump')
  })
})
