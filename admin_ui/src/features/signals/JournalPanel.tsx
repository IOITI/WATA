import { AdvancedDataTable, Badge, formatDateTime, formatNumber, FunnelChart, Panel, QueryState } from 'ioiti-ui'
import type { ColumnDef } from 'ioiti-ui'
import { useMemo } from 'react'
import { Link } from 'react-router'

import { ActionBadge } from '@/components/status'
import { AskAgentLink } from '@/features/agent/AskAgentLink'
import { localDay } from '@/features/backtests/model'
import { isSignalUuid, orderLink, signalLink } from '@/features/positions/orderLife'
import { PositionPeekLink } from '@/features/positions/PositionPeek'
import type { JournalEntry } from '@/lib/types'

import { journalFunnel } from './journalFunnel'
import { TRADER_OUTCOMES } from './signalTrace'
import { JOURNAL_EVERY_MS, useJournal } from './useJournal'

const OUTCOMES = TRADER_OUTCOMES

const OUTCOME_FILTER = Object.entries(OUTCOMES).map(([value, { label }]) => ({ value, label }))

/** Why the trader did what it did with a signal, and the position that opened; nothing where the journal says neither. */
export function DecisionDetail({ entry }: { entry: Pick<JournalEntry, 'reason' | 'position_id' | 'order_id'> }) {
  return (
    <>
      {entry.reason}
      {entry.position_id && (
        <span className="block">
          Position{' '}
          <PositionPeekLink id={entry.position_id} className="font-mono underline decoration-border underline-offset-2">
            {entry.position_id}
          </PositionPeekLink>
          {entry.order_id && (
            <>
              {' '}by order{' '}
              <Link to={orderLink(entry.order_id)} className="font-mono underline decoration-border underline-offset-2">
                {entry.order_id}
              </Link>
            </>
          )}
        </span>
      )}
    </>
  )
}

/** What the trader did with each signal it received, and why when it did not trade it. */
export function JournalPanel({ timeZone }: { timeZone: string }) {
  const journalQuery = useJournal()
  const entries = journalQuery.data?.items
  const funnel = useMemo(() => (entries ? journalFunnel(entries) : null), [entries])

  const columns = useMemo<ColumnDef<JournalEntry>[]>(
    () => [
      {
        id: 'decided_at',
        header: 'Decided',
        accessorKey: 'decided_at',
        sortable: true,
        // Its own page: every moment of its way, from its bar or its alert to its position.
        cell: ({ row }) =>
          isSignalUuid(row.signal_uuid) ? (
            <Link to={signalLink(row.signal_uuid)} className="underline decoration-border underline-offset-2 hover:decoration-foreground">
              {formatDateTime(row.decided_at, timeZone)}
            </Link>
          ) : (
            formatDateTime(row.decided_at, timeZone)
          ),
      },
      {
        id: 'action',
        header: 'Signal',
        accessorKey: 'action',
        sortable: true,
        cell: ({ row }) => <ActionBadge action={row.action} />,
      },
      { id: 'indice', header: 'Indice', accessorKey: 'indice', sortable: true },
      {
        id: 'outcome',
        header: 'Outcome',
        accessorKey: 'outcome',
        sortable: true,
        filterable: true,
        filterOptions: OUTCOME_FILTER,
        cell: ({ row }) => {
          const outcome = OUTCOMES[row.outcome] ?? { label: row.outcome, tone: 'neutral' as const }
          return <Badge tone={outcome.tone}>{outcome.label}</Badge>
        },
      },
      {
        id: 'reason',
        header: 'Detail',
        accessorKey: 'reason',
        cell: ({ row }) => (
          <span className="block max-w-[32rem] whitespace-normal">
            <DecisionDetail entry={row} />
            {!row.reason && !row.position_id && '—'}
          </span>
        ),
      },
      {
        id: 'ask',
        header: '',
        align: 'right',
        // Its day as the journal counts it: the day its decision was taken, in the trading timezone.
        cell: ({ row }) => row.decided_at ? (
          <AskAgentLink compact subject={{ kind: 'signal', id: row.signal_uuid, day: localDay(row.decided_at, timeZone) }}
            label="Ask the AI agent about this signal" />
        ) : null,
      },
    ],
    [timeZone],
  )

  return (
    <QueryState query={journalQuery} every={JOURNAL_EVERY_MS}>
      {({ items, total }) => (
        <>
          <div className="space-y-3">
            <AdvancedDataTable<JournalEntry>
              live
              title="Signal journal"
              searchPlaceholder="Search signal, reason…"
              emptyTitle="No signal handled yet"
              emptyDescription="The journal starts with the first signal the trader receives after this version is installed."
              data={items}
              // The latest are loaded: where there are more, the table says how many of how many.
              total={total}
              totalNote="The latest ones: what is searched and sorted here."
              columns={columns}
              getRowId={(row) => row.signal_uuid}
              defaultPageSize={10}
              selectable={false}
            />
            <p className="text-sm text-muted-foreground">
              A signal replaced by a newer one for the same indice before the trader read it is not listed: it never reached the trader.
            </p>
          </div>
          {funnel && (
            <Panel
              title="Where the entry signals went"
              description={`The long and short signals the trader decided, counted over the ${formatNumber(items.length)} decisions read: from ${formatDateTime(funnel.from, timeZone)} to ${formatDateTime(funnel.to, timeZone)}.`}
            >
              <FunnelChart
                className="max-w-2xl"
                stages={funnel.stages}
                formatValue={(value) => formatNumber(value)}
                summaryLabel="of the entry signals bought"
                noun="Signals"
                aria-label="Where the entry signals the trader decided went, stage by stage"
              />
            </Panel>
          )}
        </>
      )}
    </QueryState>
  )
}
