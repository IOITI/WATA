// Backtests › Portfolios › Try one: two to four configurations on one account, read from the runs they left
// (GET /api/portfolios/try). What is tried is the page's address: nothing is kept, and nothing runs, until it is kept.

import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { Button, EmptyState, Field, Hint, IconButton, MultiSelect, NumberInput, PageHeader, Panel, QueryState } from 'ioiti-ui'
import { BookmarkPlus, Layers2, X } from 'lucide-react'
import { useState } from 'react'
import { useSearchParams } from 'react-router'

import { useSession } from '@/features/auth/auth-context'
import { BacktestsDisabled } from '@/features/backtests/parts'
import { api } from '@/lib/api'
import { typedPercent } from '@/lib/percent'

import { AccountFields } from './AccountFields'
import { KeepDialog } from './KeepDialog'
import { PortfolioRead } from './PortfolioRead'
import { cashSaid, evenShares, MOST_MEMBERS, offeredConfigurations, PORTFOLIOS_KEY, triedIn, triedParams, triedProblem } from './portfolios'
import type { Tried } from './portfolios'

/** The configurations and their shares, then the account they are on. */
function MadeOf({ tried, onChange }: { tried: Tried; onChange: (tried: Tried) => void }) {
  const configurations = useQuery({ queryKey: ['backtests', 'configurations'], queryFn: api.backtestConfigurations, staleTime: 60_000 })
  const offered = offeredConfigurations(configurations.data?.items ?? [], tried.members)
  const names = new Map(offered.map((one) => [one.value, one.label]))
  const ids = tried.members.map((member) => member.configuration)
  const cash = cashSaid(tried.members)
  return (
    <Panel title="Members" description="Each on its share of the account, put back every morning.">
      <div className="flex flex-col gap-5">
        <Field label="Configurations" description={`Two to ${MOST_MEMBERS}, each with a finished run.`}>
          <MultiSelect
            options={offered}
            value={ids}
            max={MOST_MEMBERS}
            maxChips={MOST_MEMBERS}
            placeholder="Choose the configurations…"
            emptyText="No configuration with a finished run"
            onChange={(next) => onChange({ ...tried, members: evenShares(next) })}
          />
        </Field>
        {tried.members.length > 0 && (
          <ul aria-label="Shares" className="flex flex-col gap-3">
            {tried.members.map((member) => {
              const name = names.get(member.configuration) ?? member.configuration
              return (
                <li key={member.configuration} className="flex items-center gap-3 text-sm">
                  <span className="min-w-0 flex-1 break-words">{name}</span>
                  <div className="w-32 shrink-0">
                    <NumberInput
                      label={`Share of ${name}`}
                      value={member.share}
                      min={0}
                      max={100}
                      step={5}
                      suffix="%"
                      onChange={(share) => share && onChange({ ...tried, members: tried.members.map((one) => (one === member ? { ...one, share } : one)) })}
                    />
                  </div>
                  <IconButton
                    label={`Leave ${name} out`}
                    icon={<X />}
                    onClick={() => onChange({ ...tried, members: evenShares(ids.filter((id) => id !== member.configuration)) })}
                  />
                </li>
              )
            })}
          </ul>
        )}
        {tried.members.length > 1 && (
          <p className="text-sm text-muted-foreground">
            {typedPercent(Math.round(tried.members.reduce((sum, member) => sum + member.share, 0) * 100) / 100)} of the account shared out. {cash}{' '}
            <Button variant="ghost" size="sm" onClick={() => onChange({ ...tried, members: evenShares(ids) })}>Even shares</Button>
          </p>
        )}
        <AccountFields value={tried} onChange={(account) => onChange({ ...tried, ...account, capital: account.capital ?? tried.capital })} />
      </div>
    </Panel>
  )
}

export function TryPortfolioPage() {
  const { backtests_enabled: enabled } = useSession()
  const [params, setParams] = useSearchParams()
  const [keeping, setKeeping] = useState(false)
  const tried = triedIn(params)
  const problem = triedProblem(tried.members)
  const { screened: _screened, ...asked } = tried
  const query = useQuery({
    queryKey: [...PORTFOLIOS_KEY, 'try', asked],
    queryFn: () => api.tryPortfolio(asked),
    enabled: enabled && !problem,
    placeholderData: keepPreviousData,
  })
  const read = problem ? undefined : query.data
  const why = problem ?? (read && read.sessions === 0 ? 'No session that all of them tested' : null)
  return (
    <>
      <PageHeader
        title="Try a portfolio"
        description="Several configurations on one account, read from the runs they left. Nothing runs, and nothing trades."
        actions={
          enabled && (
            <Hint content={why ?? undefined} wrap={!!why}>
              <Button size="sm" disabled={!!why || !read} leftIcon={<BookmarkPlus aria-hidden className="size-3.5" />} onClick={() => setKeeping(true)}>Keep it</Button>
            </Hint>
          )
        }
      />
      {!enabled ? <BacktestsDisabled /> : (
        <div className="flex flex-col gap-6">
          <MadeOf tried={tried} onChange={(next) => setParams(triedParams(next), { replace: true })} />
          {problem ? (
            <EmptyState icon={<Layers2 />} title="Nothing to read yet" description={`${problem}.`} />
          ) : (
            <QueryState query={query} className="flex flex-col gap-6">{(found) => <PortfolioRead read={found} />}</QueryState>
          )}
        </div>
      )}
      {keeping && read && <KeepDialog tried={tried} name={read.members.map((member) => member.name).join(' + ')} onClose={() => setKeeping(false)} />}
    </>
  )
}
