import { useQuery } from '@tanstack/react-query'
import {
  Alert,
  AlertDescription,
  Badge,
  EmptyText,
  formatMoney,
  formatRelative,
  LiveList,
  LiveListItem,
  PageHeader,
  Panel,
  QueryState,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeaderCell,
  TableRow,
  useNow,
} from 'ioiti-ui'

import { ActionBadge } from '@/components/status'
import { useNarrow } from '@/components/useNarrow'
import { api } from '@/lib/api'
import type { WatchlistItem } from '@/lib/types'

const EVERY_MS = 10_000

function StateBadge({ item }: { item: WatchlistItem }) {
  if (!item.available) {
    return (
      <Badge tone="warning" dot>
        Nothing cached
      </Badge>
    )
  }
  if (item.stale) {
    return (
      <Badge tone="warning" dot>
        Stale price
      </Badge>
    )
  }
  return (
    <Badge tone="success" dot>
      Ready
    </Badge>
  )
}

/** What a line is of: the index and the direction together, since an index has a line for each. */
function Target({ item }: { item: WatchlistItem }) {
  return (
    <span className="inline-flex items-center gap-2 whitespace-nowrap font-medium">
      {item.indice}
      <ActionBadge action={item.direction} />
    </span>
  )
}

const keyOf = (item: WatchlistItem) => `${item.indice}-${item.direction}`

/** The turbos kept ready, a line each; on a phone one under the other, its state beside what it is of. */
function Kept({ items }: { items: WatchlistItem[] }) {
  // Counted each second, so that "3 s ago" goes on between two answers.
  const now = useNow(1_000)
  const narrow = useNarrow()
  const money = (value: number | null | undefined, item: WatchlistItem) => formatMoney(value, item.currency ?? 'EUR')
  if (narrow) {
    return (
      <LiveList aria-label="Turbos kept ready">
        {items.map((item) => (
          <LiveListItem key={keyOf(item)} className="space-y-1 py-3 text-sm">
            <span className="flex items-center justify-between gap-3">
              <Target item={item} />
              <StateBadge item={item} />
            </span>
            {item.available && (
              <>
                <span className="block">{item.description ?? '—'}</span>
                <span className="block tabular-nums text-muted-foreground">
                  Bid {money(item.latest_bid, item)} · ask {money(item.latest_ask, item)} · seen {formatRelative(item.price_updated_at, now)}
                </span>
              </>
            )}
            <span className="block text-muted-foreground">Searched {formatRelative(item.search_refreshed_at, now)}</span>
          </LiveListItem>
        ))}
      </LiveList>
    )
  }
  return (
    <Table density="compact" className="min-w-[44rem]">
      <TableHead>
        <TableRow>
          <TableHeaderCell>Index</TableHeaderCell>
          <TableHeaderCell>Turbo</TableHeaderCell>
          <TableHeaderCell numeric>Bid</TableHeaderCell>
          <TableHeaderCell numeric>Ask</TableHeaderCell>
          <TableHeaderCell>Price seen</TableHeaderCell>
          <TableHeaderCell>Search refreshed</TableHeaderCell>
          <TableHeaderCell>State</TableHeaderCell>
        </TableRow>
      </TableHead>
      <TableBody>
        {items.map((item) => (
          <TableRow key={keyOf(item)}>
            <TableCell>
              <Target item={item} />
            </TableCell>
            <TableCell>
              {item.available ? (
                <>
                  <p className="max-w-[22rem] truncate font-medium">{item.description ?? '—'}</p>
                  {item.symbol && <p className="text-xs text-muted-foreground">{item.symbol}</p>}
                </>
              ) : (
                <span className="text-muted-foreground">—</span>
              )}
            </TableCell>
            <TableCell numeric>{money(item.latest_bid, item)}</TableCell>
            <TableCell numeric>{money(item.latest_ask, item)}</TableCell>
            <TableCell>{formatRelative(item.price_updated_at, now)}</TableCell>
            <TableCell>{formatRelative(item.search_refreshed_at, now)}</TableCell>
            <TableCell>
              <StateBadge item={item} />
            </TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  )
}

export function WatchlistPage() {
  const watchlistQuery = useQuery({ queryKey: ['watchlist'], queryFn: api.watchlist, refetchInterval: EVERY_MS })
  return (
    <>
      <PageHeader title="Watchlist" description="The turbo the trader would buy now, for each index and direction." />
      <QueryState query={watchlistQuery} every={EVERY_MS}>
        {(watchlist) => (
          <>
            {!watchlist.enabled && (
              <Alert tone="neutral">
                <AlertDescription>
                  The watchlist manager is switched off in the configuration: the trader searches for a turbo when a
                  signal arrives.
                </AlertDescription>
              </Alert>
            )}
            {watchlist.error && (
              <Alert tone="danger" role="alert">
                <AlertDescription>The watchlist manager did not answer: {watchlist.error}</AlertDescription>
              </Alert>
            )}
            {watchlist.enabled && !watchlist.error && (
              <Panel bodyClassName="pt-2">
                {watchlist.items.length === 0 ? (
                  <EmptyText>
                    No index is allowed in the configuration (rule <code>allowed_indices</code>).
                  </EmptyText>
                ) : (
                  <Kept items={watchlist.items} />
                )}
              </Panel>
            )}
          </>
        )}
      </QueryState>
    </>
  )
}
