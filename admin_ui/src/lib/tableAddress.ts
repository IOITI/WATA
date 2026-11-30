import type { DataTableState } from 'ioiti-ui'

/**
 * A data table's search, filters, sort and page, kept in the page's address: a reload, the browser's Back or a link
 * sent to someone shows the same rows. What is as at first is not written, so an address stays short.
 *
 *   ?q=24150&action=long&sort=profit_loss&order=asc&page=3&size=50
 */

export interface TableAddress {
  /** The ids of the columns that filter: each is a parameter of its own name, given once for each value. */
  filters?: readonly string[]
  /** The rows of a page where the address says nothing. */
  pageSize: number
  /** What the search starts with where the address has no `q` (a link that looks for one row). */
  search?: string
}

const OWN = ['q', 'sort', 'order', 'page', 'size']

function whole(text: string | null, least: number): number | null {
  const number = text === null ? Number.NaN : Number(text)
  return Number.isInteger(number) && number >= least ? number : null
}

export function tableStateOf(params: URLSearchParams, { filters = [], pageSize, search = '' }: TableAddress): DataTableState {
  const sort = params.get('sort')
  const found: Record<string, string[]> = {}
  for (const id of filters) {
    const values = params.getAll(id)
    if (values.length > 0) found[id] = values
  }
  return {
    // An empty `q` is a search emptied by hand: not the one a link came with.
    search: params.get('q') ?? search,
    filters: found,
    sort: sort ? { column: sort, direction: params.get('order') === 'asc' ? 'asc' : 'desc' } : null,
    page: whole(params.get('page'), 1) ?? 1,
    pageSize: whole(params.get('size'), 1) ?? pageSize,
  }
}

/** The address's parameters with the table's state written among them; the page's other parameters are kept. */
export function withTableState(params: URLSearchParams, state: DataTableState, { filters = [], pageSize, search = '' }: TableAddress): URLSearchParams {
  const next = new URLSearchParams(params)
  for (const name of [...OWN, ...filters]) next.delete(name)
  if (state.search !== search) next.set('q', state.search)
  for (const id of filters) for (const value of state.filters[id] ?? []) next.append(id, value)
  if (state.sort) {
    next.set('sort', state.sort.column)
    next.set('order', state.sort.direction)
  }
  if (state.page > 1) next.set('page', String(state.page))
  if (state.pageSize !== undefined && state.pageSize !== pageSize) next.set('size', String(state.pageSize))
  return next
}
