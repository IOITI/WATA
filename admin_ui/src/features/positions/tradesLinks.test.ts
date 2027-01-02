import { param } from 'ioiti-ui'
import { describe, expect, it } from 'vitest'

import { closedPositionsHref, dayOrdersHref } from './tradesLinks'

const read = (href: string) => new URL(href, 'http://wata').searchParams

describe('where a figure of the results leads', () => {
  it('is to the positions closed on its days, as the page reads them in its address', () => {
    const address = read(closedPositionsHref({ from: '2026-10-20', to: '2026-10-22', search: 'TURBO LONG NASDAQ-100 KO 24150 SG' }))

    expect(address.get('status')).toBe('closed')
    expect(address.get('q')).toBe('TURBO LONG NASDAQ-100 KO 24150 SG')
    expect(param.range().read(address.getAll('period'))).toEqual(param.range().read(['2026-10-20..2026-10-22']))
  })

  it('is to every position closed where the figure has no first day', () => {
    expect(closedPositionsHref({ from: null, to: '2026-10-22' })).toBe('/positions?status=closed')
  })

  it('is to the orders of its day', () => {
    expect(read(dayOrdersHref('2026-10-20')).get('period')).toBe('2026-10-20..2026-10-20')
  })
})
