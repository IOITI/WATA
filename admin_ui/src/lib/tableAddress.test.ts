import type { DataTableState } from 'ioiti-ui'
import { describe, expect, it } from 'vitest'

import { tableStateOf, withTableState } from './tableAddress'

const ADDRESS = { filters: ['action'], pageSize: 20 }
const FIRST: DataTableState = { search: '', filters: {}, sort: null, page: 1, pageSize: 20 }

describe("a table's state in the address", () => {
  it('is the first page, unsearched and unsorted, where the address says nothing', () => {
    expect(tableStateOf(new URLSearchParams('status=closed'), ADDRESS)).toEqual(FIRST)
    expect(withTableState(new URLSearchParams('status=closed'), FIRST, ADDRESS).toString()).toBe('status=closed')
  })

  it('is read as it was written, the other parameters of the page kept', () => {
    const state: DataTableState = {
      search: '24150', filters: { action: ['long', 'short'] }, sort: { column: 'profit_loss', direction: 'asc' }, page: 3, pageSize: 50,
    }

    const written = withTableState(new URLSearchParams('status=closed&page=9&action=old'), state, ADDRESS)

    expect(written.toString()).toBe('status=closed&q=24150&action=long&action=short&sort=profit_loss&order=asc&page=3&size=50')
    expect(tableStateOf(written, ADDRESS)).toEqual(state)
  })

  it('starts with the search a link came with, until it is changed or emptied by hand', () => {
    const linked = { ...ADDRESS, search: '5098' }
    const params = new URLSearchParams('find=5098')

    expect(tableStateOf(params, linked).search).toBe('5098')
    expect(withTableState(params, { ...FIRST, search: '5098' }, linked).toString()).toBe('find=5098')

    const emptied = withTableState(params, FIRST, linked)
    expect(emptied.toString()).toBe('find=5098&q=')
    expect(tableStateOf(emptied, linked).search).toBe('')
  })

  it('takes a page or a size that is no whole number above zero for the first, and a sort descending unless said', () => {
    const state = tableStateOf(new URLSearchParams('page=0&size=many&sort=closed&order=up'), ADDRESS)

    expect(state).toMatchObject({ page: 1, pageSize: 20, sort: { column: 'closed', direction: 'desc' } })
  })
})
