// Where a figure of the results leads: to the trades it counts. Pure, beside orderLife.ts's links to one position or order.

/** So many days of an address, as ioiti-ui's `useAddressRange` reads them. */
const daysOf = (from: string, to: string) => `${from}..${to}`

/** The positions closed from a day to another, both included, or ever; `search`: those of one instrument. */
export function closedPositionsHref({ from, to, search }: { from?: string | null; to?: string | null; search?: string }): string {
  const query = new URLSearchParams({ status: 'closed' })
  if (from && to) query.set('period', daysOf(from, to))
  if (search) query.set('q', search)
  return `/positions?${query}`
}

/** The orders of a day. */
export function dayOrdersHref(day: string): string {
  return `/orders?${new URLSearchParams({ period: daysOf(day, day) })}`
}
