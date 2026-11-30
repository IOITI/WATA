import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { AdvancedDataTable, ALL_TIME, Tabs, DateRangeFilter, ExportButton, PageHeader, QueryState, rangeParams } from 'ioiti-ui'
import type { DataTableState, DateRange } from 'ioiti-ui'
import { RouterLink } from 'ioiti-ui/react-router'
import { useCallback, useMemo, useState } from 'react'
import { useSearchParams } from 'react-router'

import { AgentSheet } from '@/features/agent/AgentSheet'
import { AgentVerdict } from '@/features/agent/AgentVerdict'
import { AskAgentLink } from '@/features/agent/AskAgentLink'
import { useSession } from '@/features/auth/auth-context'
import { api } from '@/lib/api'
import type { PositionsParams } from '@/lib/api'
import { tableStateOf, withTableState } from '@/lib/tableAddress'
import type { Position } from '@/lib/types'
import { useDebounced } from '@/lib/useDebounced'

import { POSITION_CSV, positionColumns } from './columns'
import { ExportPositions } from './ExportPositions'
import { LivePositionChart } from './LivePositionChart'
import { PositionChart } from './PositionChart'
import { PositionOrders } from './PositionOrders'

type StatusFilter = 'open' | 'closed' | 'all'

// Each tab has its address (`?status=`), and can be opened in another tab; the open positions are the page's own.
const STATUSES: StatusFilter[] = ['open', 'closed', 'all']

function statusHref(status: StatusFilter): string {
  return status === 'open' ? '?' : `?status=${status}`
}

const TABS = [
  { id: 'open', label: 'Open', href: statusHref('open') },
  { id: 'closed', label: 'Closed', href: statusHref('closed') },
  { id: 'all', label: 'All', href: statusHref('all') },
]

const TABLE_TEXT: Record<StatusFilter, { title: string; emptyTitle: string; emptyDescription?: string }> = {
  open: {
    title: 'Open positions',
    emptyTitle: 'No open position',
    emptyDescription: 'The trader holds nothing right now.',
  },
  closed: { title: 'Closed positions', emptyTitle: 'No closed position in this range' },
  all: { title: 'Open and closed positions', emptyTitle: 'No position in this range' },
}

const PAGE_SIZE = 20
// The column that filters: its values are in the address under its name, and asked of the server by it.
const FILTERS = ['action']
// What is typed in the search asks the server once the typing pauses.
const SEARCH_PAUSE_MS = 250

export function PositionsPage() {
  const { timezone, actions_enabled: actionsEnabled } = useSession()
  const [searchParams, setSearchParams] = useSearchParams()
  // A link from an order: its position, open or closed, with its orders shown.
  const find = searchParams.get('find') ?? ''
  const status = STATUSES.find((candidate) => candidate === searchParams.get('status')) ?? (find ? 'all' : 'open')
  const [range, setRange] = useState<DateRange>(ALL_TIME)
  const params = rangeParams(range)
  const columns = useMemo(() => positionColumns(timezone, status, { canClose: actionsEnabled }), [timezone, status, actionsEnabled])

  // The table's search, filter, sort and page are in the address: a reload or the browser's Back shows the same rows.
  const address = useMemo(() => ({ filters: FILTERS, pageSize: PAGE_SIZE, search: find }), [find])
  const state = useMemo(() => tableStateOf(searchParams, address), [searchParams, address])
  const setState = useCallback(
    (next: DataTableState) => setSearchParams((current) => withTableState(current, next, address), { replace: true }),
    [setSearchParams, address],
  )

  // The open positions are few and come whole, with their live value: the table pages them itself. The closed ones
  // are every trade ever made: the server gives a page of them, sorted, searched and filtered there.
  const served = status !== 'open'
  // While something is being typed, the server is asked what it was asked before (the page the search will leave
  // included); a page, a sort or a filter chosen asks at once.
  const settled = useDebounced(state, SEARCH_PAUSE_MS)
  const wanted = state.search === settled.search ? state : settled
  const size = wanted.pageSize ?? PAGE_SIZE
  const sortedBy = columns.find((column) => column.id === wanted.sort?.column)?.accessorKey
  const listed: PositionsParams = {
    ...params,
    status: status === 'all' ? undefined : status,
    q: wanted.search,
    action: wanted.filters.action,
    sort: sortedBy === undefined ? undefined : String(sortedBy),
    direction: sortedBy === undefined ? undefined : wanted.sort?.direction,
  }
  const asked: PositionsParams = served ? { ...listed, limit: size, offset: (wanted.page - 1) * size } : { status: 'open' }

  const positionsQuery = useQuery({
    queryKey: ['positions', asked],
    queryFn: () => api.positions(asked),
    // Open positions carry a live value that the monitor publishes every few seconds.
    refetchInterval: status === 'open' ? 5_000 : 15_000,
    placeholderData: keepPreviousData,
  })
  const page = positionsQuery.data

  return (
    <>
      <PageHeader
        title="Positions"
        description={`What the trader and the position monitor recorded. Times are in ${timezone}.`}
      />

      <div className="flex flex-wrap items-center justify-between gap-3">
        <Tabs
          tabs={TABS}
          value={status}
          // The position that was looked for has been seen: the other tabs start unsearched.
          onChange={(tab) => setSearchParams(tab === 'open' ? {} : { status: tab }, { replace: true })}
          linkComponent={RouterLink}
          renderContent={false}
        />
        <div className="flex flex-wrap items-center gap-2">
          {status !== 'open' && <DateRangeFilter value={range} onChange={setRange} />}
          {served ? (
            // Every position the days, the search and the filter leave, not the page shown alone.
            <ExportPositions name={`wata-positions-${status}`} params={listed} disabled={!page || page.total === 0} />
          ) : (
            <ExportButton name={`wata-positions-${status}`} rows={page?.items ?? []} columns={POSITION_CSV} />
          )}
        </div>
      </div>

      <QueryState isPending={positionsQuery.isPending} error={positionsQuery.error} hasData={!!page}>
        {page && (
          <AdvancedDataTable<Position>
            // The columns change with the tab, and a link that looks for a position opens its row.
            key={`${status}:${find}`}
            title={TABLE_TEXT[status].title}
            emptyTitle={TABLE_TEXT[status].emptyTitle}
            emptyDescription={TABLE_TEXT[status].emptyDescription}
            searchPlaceholder="Search instrument, id…"
            data={page.items}
            columns={columns}
            getRowId={(row) => row.position_id}
            defaultPageSize={PAGE_SIZE}
            selectable={false}
            state={state}
            onStateChange={setState}
            paging={served ? 'server' : 'client'}
            total={served ? page.total : undefined}
            // While another page, another sort or another tab comes, the rows there stay in place, dimmed.
            refreshing={positionsQuery.isPlaceholderData}
            initialExpandedRowIds={find ? [find] : undefined}
            renderSubComponent={(row) => (
              <div className="space-y-4">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <AgentVerdict about={`position:${row.position_id}`} />
                  <AskAgentLink subject={{ kind: 'position', id: row.position_id }} />
                </div>
                {row.position_status === 'Open' ? <LivePositionChart position={row} /> : <PositionChart position={row} />}
                <PositionOrders positionId={row.position_id} />
              </div>
            )}
          />
        )}
      </QueryState>
      <AgentSheet />
    </>
  )
}
