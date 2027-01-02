// Backtests › Portfolios: several configurations on one account, those that are kept (GET /api/portfolios), each beside its
// best member alone. Research only: WATA trades one strategy an index.

import { useQuery } from '@tanstack/react-query'
import { AdvancedDataTable, Alert, AlertDescription, Badge, ButtonLink, formatDateTime, formatDay, formatPercent, Hint, PageHeader, QueryState, SignedValue } from 'ioiti-ui'
import type { ColumnDef } from 'ioiti-ui'
import { Plus } from 'lucide-react'
import { useMemo } from 'react'
import { Link } from 'react-router'

import { ClaudeBadge } from '@/components/status'
import { useSession } from '@/features/auth/auth-context'
import { BacktestsDisabled } from '@/features/backtests/parts'
import { api } from '@/lib/api'
import { typedPercent } from '@/lib/percent'
import type { PortfolioListed } from '@/lib/types'

import { headlineSaid, PORTFOLIOS_KEY, portfolioPath, tryPath } from './portfolios'

const percent = (value: number | null | undefined) => (value === null || value === undefined ? '—' : <SignedValue value={value} kind="percent" />)

function columnsOf(timezone: string): ColumnDef<PortfolioListed>[] {
  return [
    {
      id: 'portfolio',
      header: 'Portfolio',
      accessorFn: (row) => `${row.name} ${(row.names ?? []).join(' ')}`,
      sortable: true,
      cell: ({ row }) => (
        <div className="min-w-0 max-w-[30rem] whitespace-normal">
          <Link to={portfolioPath(row.id)} data-page-name="" className="font-medium underline-offset-4 hover:underline">{row.name}</Link>
          {row.made_by === 'claude' && <ClaudeBadge className="ml-2" />}
          <p className="text-xs text-muted-foreground">
            {row.members.map((member, index) => `${typedPercent(member.share)} ${row.names?.[index] ?? member.configuration}`).join(', ')}
          </p>
          {row.experiment && <p className="text-xs text-muted-foreground">In the experiment {row.experiment.title}{row.experiment.candidate ? ', its candidate' : ''}</p>}
        </div>
      ),
    },
    {
      id: 'sessions',
      header: 'Sessions',
      accessorFn: (row) => row.headline?.sessions ?? 0,
      sortable: true,
      cell: ({ row }) => (
        <div className="min-w-0 max-w-56 whitespace-normal">
          {row.why_not ? <Badge tone="warning">Cannot be read</Badge> : headlineSaid(row)}
          {row.why_not && <p className="mt-1 text-xs text-muted-foreground">{row.why_not}.</p>}
          {row.headline?.first && row.headline.last && <p className="text-xs text-muted-foreground">{formatDay(row.headline.first, false)} to {formatDay(row.headline.last, false)}</p>}
        </div>
      ),
    },
    { id: 'total', header: 'Together', accessorFn: (row) => row.headline?.portfolio?.total_percent ?? null, sortable: true, align: 'right', cell: ({ row }) => percent(row.headline?.portfolio?.total_percent) },
    { id: 'fall', header: 'Worst fall', accessorFn: (row) => row.headline?.portfolio?.worst_drawdown ?? null, sortable: true, align: 'right', cell: ({ row }) => percent(row.headline?.portfolio?.worst_drawdown) },
    {
      id: 'best',
      header: 'Best member alone',
      accessorFn: (row) => row.headline?.alone?.total_percent ?? null,
      sortable: true,
      align: 'right',
      cell: ({ row }) => (
        <>
          {percent(row.headline?.alone?.total_percent)}
          {row.headline?.alone && <span className="block text-xs text-muted-foreground">worst fall {formatPercent(row.headline.alone.worst_drawdown, true)}</span>}
        </>
      ),
    },
    { id: 'made', header: 'Kept', accessorKey: 'made_at', sortable: true, cell: ({ row }) => formatDateTime(row.made_at, timezone, false) },
  ]
}

export function PortfoliosPage() {
  const { timezone, backtests_enabled: enabled } = useSession()
  const query = useQuery({ queryKey: [...PORTFOLIOS_KEY], queryFn: api.portfolios, enabled })
  const columns = useMemo(() => columnsOf(timezone), [timezone])
  const full = query.data && query.data.portfolios.length >= query.data.most
  return (
    <>
      <PageHeader
        title="Portfolios"
        description="Backtest configurations that share one account: whether together they fall less deep than the best of them alone."
        actions={
          enabled && (
            <Hint content={full ? `${query.data.most} are kept at most: remove one first` : undefined}>
              <ButtonLink href={tryPath({ members: [] })} size="sm" leftIcon={<Plus aria-hidden className="size-3.5" />}>Try a portfolio</ButtonLink>
            </Hint>
          )
        }
      />
      {!enabled ? <BacktestsDisabled /> : (
        <QueryState query={query} className="flex flex-col gap-6">
          {(found) => (
            <>
              <Alert tone="neutral">
                <AlertDescription>
                  A study: WATA trades one strategy an index, and nothing here trades. To look for a second strategy, open a configuration and choose “What would complement it?”.
                </AlertDescription>
              </Alert>
              <AdvancedDataTable<PortfolioListed>
                title="Kept"
                searchPlaceholder="Search a portfolio…"
                emptyTitle="No portfolio yet"
                emptyDescription="Try two configurations together, then keep the portfolio to follow it as their runs go on."
                data={found.portfolios}
                columns={columns}
                getRowId={(row) => row.id}
                defaultPageSize={10}
                selectable={false}
              />
            </>
          )}
        </QueryState>
      )}
    </>
  )
}
