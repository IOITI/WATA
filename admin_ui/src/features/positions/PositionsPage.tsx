import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { AdvancedDataTable, DateRangeFilter, ExportButton, FilterBar, Freshness, PageHeader, param, QueryState, rangeParams, TabPanel, Tabs, useNow } from 'ioiti-ui'
import { RouterLink, useAddress, useAddressParam, useAddressRange, useAddressTable } from 'ioiti-ui/react-router'
import { useMemo, useState } from 'react'

import { AgentSheet } from '@/features/agent/AgentSheet'
import { AgentVerdict } from '@/features/agent/AgentVerdict'
import { AskAgentLink } from '@/features/agent/AskAgentLink'
import { useSession } from '@/features/auth/auth-context'
import { localDay } from '@/features/backtests/model'
import { api } from '@/lib/api'
import type { PositionsParams } from '@/lib/api'
import type { Position } from '@/lib/types'

import { POSITION_CSV, positionColumns } from './columns'
import { ExportPositions } from './ExportPositions'
import { PositionChart } from './PositionChart'
import { PositionExits } from './PositionExits'
import { PositionOrders } from './PositionOrders'

type StatusFilter = 'open' | 'closed' | 'all'

// Each tab has its address (`?status=`), and can be opened in another tab; the open positions are the page's own.
const STATUS = param.oneOf(['open', 'closed', 'all'], 'open')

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

/** A position still open, under its row: where WATA sells it, and its turbo since the purchase. */
function Held({ position, timeZone }: { position: Position; timeZone: string }) {
  const now = useNow(15_000)
  return (
    <>
      <PositionExits position={position} timeZone={timeZone} now={now} />
      <PositionChart position={position} today={localDay(new Date(now).toISOString(), timeZone)} />
    </>
  )
}

export function PositionsPage() {
  const { timezone, actions_enabled: actionsEnabled } = useSession()
  const [address, update] = useAddress()
  // A link from an order: its position, open or closed, with its orders shown.
  const find = address.get('find') ?? ''
  const [chosen] = useAddressParam('status', STATUS)
  const status: StatusFilter = find && !address.has('status') ? 'all' : chosen
  // The closed positions' days, in the address too (`?period=30`): all of them by default.
  const [range, setRange] = useAddressRange('period', { default: 'all' })
  const params = rangeParams(range)
  const columns = useMemo(() => positionColumns(timezone, status, { canClose: actionsEnabled }), [timezone, status, actionsEnabled])

  // The table's search, filter, sort and page are in the address: a reload or the browser's Back shows the same rows.
  // What is typed in the search asks the server once the typing pauses (`asked`).
  const table = useAddressTable({ filters: FILTERS, pageSize: PAGE_SIZE, search: find })

  // The open positions are few and come whole, with their live value: the table pages them itself. The closed ones
  // are every trade ever made: the server gives a page of them, sorted, searched and filtered there.
  const served = status !== 'open'
  const wanted = table.asked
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

  // Open positions carry a live value that the monitor publishes every few seconds.
  const every = status === 'open' ? 5_000 : 15_000
  const positionsQuery = useQuery({
    queryKey: ['positions', asked],
    queryFn: () => api.positions(asked),
    refetchInterval: every,
    // The rows there stay, dimmed by QueryState, while another page, sort or tab comes.
    placeholderData: keepPreviousData,
  })
  const page = positionsQuery.data
  // The tab whose rows are shown: the one chosen, once its own are there. The rows of the one before stay under their
  // own title until then, dimmed, and the view then comes from its tab's side.
  const [shown, setShown] = useState(status)
  if (shown !== status && !positionsQuery.isPlaceholderData) setShown(status)
  const shownColumns = useMemo(() => positionColumns(timezone, shown, { canClose: actionsEnabled }), [timezone, shown, actionsEnabled])

  return (
    <>
      <PageHeader
        title="Positions"
        description={`What the trader and the position monitor recorded. Times are in ${timezone}.`}
        actions={<Freshness query={positionsQuery} every={every} />}
      />

      <FilterBar
        end={
          <>
            {status !== 'open' && <DateRangeFilter value={range} onChange={setRange} />}
            {served ? (
              // Every position the days, the search and the filter leave, not the page shown alone.
              <ExportPositions name={`wata-positions-${status}`} params={listed} disabled={!page || page.total === 0} />
            ) : (
              <ExportButton name={`wata-positions-${status}`} rows={page?.items ?? []} columns={POSITION_CSV} />
            )}
          </>
        }
      >
        <Tabs
          tabs={TABS}
          value={status}
          // The position that was looked for has been seen: the other tabs start unsearched, on all their days.
          onChange={(tab) =>
            update((query) => {
              for (const name of [...query.keys()]) query.delete(name)
              if (tab !== 'open') query.set('status', tab)
            })
          }
          linkComponent={RouterLink}
          renderContent={false}
        />
      </FilterBar>

      <TabPanel tabs={TABS} value={shown}>
        <QueryState query={positionsQuery} every={every}>
          {(page) => (
            <AdvancedDataTable<Position>
              live
              // The columns change with the tab, and a link that looks for a position opens its row.
              key={`${shown}:${find}`}
              title={TABLE_TEXT[shown].title}
              emptyTitle={TABLE_TEXT[shown].emptyTitle}
              emptyDescription={TABLE_TEXT[shown].emptyDescription}
              searchPlaceholder="Search instrument, id…"
              data={page.items}
              columns={shownColumns}
              getRowId={(row) => row.position_id}
              defaultPageSize={PAGE_SIZE}
              selectable={false}
              state={table.state}
              onStateChange={table.onStateChange}
              paging={shown === 'open' ? 'client' : 'server'}
              total={shown === 'open' ? undefined : page.total}
              initialExpandedRowIds={find ? [find] : undefined}
              renderSubComponent={(row) => (
                <div className="space-y-4">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <AgentVerdict about={`position:${row.position_id}`} />
                    <AskAgentLink subject={{ kind: 'position', id: row.position_id }} />
                  </div>
                  {row.position_status === 'Open' ? <Held position={row} timeZone={timezone} /> : <PositionChart position={row} />}
                  <PositionOrders positionId={row.position_id} />
                </div>
              )}
            />
          )}
        </QueryState>
      </TabPanel>
      <AgentSheet />
    </>
  )
}
