// A portfolio that is kept (/backtests/portfolios/<id>): its figures, read again from its members' newest runs, what is kept
// of it, and what may change of it: its name, its account and the day limit. Its members and their shares never do.

import { useQuery } from '@tanstack/react-query'
import { Alert, AlertDescription, Badge, Button, ButtonLink, ConfirmAction, Dialog, ErrorText, formatDateTime, formatMoney, InlineEdit, PageHeader, QueryState, TextLink, useDescribeError } from 'ioiti-ui'
import { useAction } from 'ioiti-ui/react-query'
import { SlidersHorizontal, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { useNavigate, useParams } from 'react-router'

import { NotFoundState } from '@/components/NotFoundState'
import { ClaudeBadge } from '@/components/status'
import { AgentSheet } from '@/features/agent/AgentSheet'
import { AgentVerdict } from '@/features/agent/AgentVerdict'
import { AskAgentLink } from '@/features/agent/AskAgentLink'
import { useSession } from '@/features/auth/auth-context'
import { BacktestsDisabled } from '@/features/backtests/parts'
import { api, isNotFound } from '@/lib/api'
import type { PortfolioChanges } from '@/lib/api'
import { typedPercent } from '@/lib/percent'
import type { PortfolioKept } from '@/lib/types'

import { AccountFields } from './AccountFields'
import type { Account } from './AccountFields'
import { PortfolioRead } from './PortfolioRead'
import { PORTFOLIO_NOT_FOUND, PORTFOLIOS_KEY, PORTFOLIOS_PATH, tryPath } from './portfolios'

const keyOf = (id: string) => [...PORTFOLIOS_KEY, id]

function AccountDialog({ kept, revision, onClose }: { kept: PortfolioKept; revision: string; onClose: () => void }) {
  const [account, setAccount] = useState<Account>({ capital: kept.capital, loss_percent: kept.loss_percent, target_percent: kept.target_percent })
  const save = useAction({
    mutationFn: () => api.changePortfolio(kept.id, {
      revision, capital: account.capital ?? kept.capital, limits: { loss_percent: account.loss_percent, target_percent: account.target_percent },
    }),
    invalidates: [PORTFOLIOS_KEY],
    failure: 'inline',
    onSuccess: onClose,
  })
  return (
    <Dialog
      open
      size="lg"
      title="Account"
      description="What it starts with, and one day limit for all of its members. The figures are counted again."
      onClose={save.isPending ? () => {} : onClose}
      footer={
        <>
          <Button variant="ghost" size="sm" onClick={onClose} disabled={save.isPending}>Cancel</Button>
          <Button size="sm" pending={save.isPending} onClick={() => save.mutate()}>Save</Button>
        </>
      }
    >
      <div className="flex flex-col gap-4">
        <AccountFields value={account} onChange={setAccount} />
        <ErrorText error={save.error} />
      </div>
    </Dialog>
  )
}

function KeptLine({ kept, timezone }: { kept: PortfolioKept; timezone: string }) {
  const limits = [kept.loss_percent && `a loss of ${typedPercent(kept.loss_percent)}`, kept.target_percent && `a gain of ${typedPercent(kept.target_percent)}`].filter(Boolean)
  return (
    <p className="flex flex-wrap items-center gap-x-2 gap-y-1 text-sm text-muted-foreground">
      {kept.made_by === 'claude' ? <ClaudeBadge /> : null}
      <span>
        Kept {formatDateTime(kept.made_at, timezone, false)}, {formatMoney(kept.capital, 'EUR')} to start with
        {limits.length > 0 && `, the day ended at ${limits.join(' or ')}`}
        {kept.screened > 0 && `, chosen among ${kept.screened} candidates`}.
      </span>
      {kept.experiment && (
        <span>
          A try of the experiment <TextLink href="/backtests/experiments">{kept.experiment.title}</TextLink>
          {kept.experiment.candidate && <> <Badge tone="neutral" variant="outline">Its candidate</Badge></>}
        </span>
      )}
    </p>
  )
}

export function PortfolioPage() {
  const { portfolioId = '' } = useParams()
  const { timezone, backtests_enabled: enabled } = useSession()
  const describe = useDescribeError()
  const navigate = useNavigate()
  const [doing, setDoing] = useState<'account' | 'remove' | null>(null)
  const query = useQuery({ queryKey: keyOf(portfolioId), queryFn: () => api.portfolio(portfolioId), enabled })
  const gone = isNotFound(query.error)
  // A member of its is gone: it cannot be read, and the list still says which it is, and the revision to remove it from.
  const listed = useQuery({ queryKey: [...PORTFOLIOS_KEY], queryFn: api.portfolios, enabled: enabled && !!query.error && !gone })
  const change = useAction({
    mutationFn: (changes: Omit<PortfolioChanges, 'revision'>) => api.changePortfolio(portfolioId, { revision: query.data?.revision ?? '', ...changes }),
    invalidates: [PORTFOLIOS_KEY],
    failure: 'inline',
  })
  const remove = useAction({
    mutationFn: () => api.removePortfolio(portfolioId, query.data?.revision ?? listed.data?.revision ?? ''),
    invalidates: [['experiments']],
    failure: 'inline',
    success: { title: 'Removed', description: 'Its members’ configurations and their runs stay.' },
    onSuccess: () => navigate(PORTFOLIOS_PATH),
  })
  const whole = query.data
  if (gone) return <NotFoundState {...PORTFOLIO_NOT_FOUND} />
  const kept = whole?.kept
  const name = kept?.name ?? listed.data?.portfolios.find((one) => one.id === portfolioId)?.name
  const removing = (whole || listed.data) && (
    <Button size="sm" variant="ghost" leftIcon={<Trash2 aria-hidden className="size-3.5" />} onClick={() => setDoing('remove')}>Remove</Button>
  )
  const subject = kept ? { kind: 'portfolio' as const, id: kept.id, label: kept.name } : null
  return (
    <>
      <PageHeader
        title={name ?? (query.isLoading ? undefined : 'Portfolio')}
        description={whole ? whole.members.map((member) => `${typedPercent(member.share)} ${member.name}`).join(', ') : undefined}
        actions={
          subject && kept ? (
            <>
              <AskAgentLink subject={subject} />
              <Button size="sm" variant="outline" leftIcon={<SlidersHorizontal aria-hidden className="size-3.5" />} onClick={() => setDoing('account')}>Account</Button>
              <ButtonLink href={tryPath({ ...kept, experiment: kept.experiment?.verdict === null ? kept.experiment.id : null, screened: 0 })} size="sm" variant="outline">Try other shares</ButtonLink>
              {removing}
            </>
          ) : removing
        }
      />
      {!enabled ? <BacktestsDisabled /> : (
        <QueryState query={query} className="flex flex-col gap-6">
          {(found) => (
            <>
              <div className="flex flex-col gap-2">
                <InlineEdit
                  label="Name of the portfolio"
                  value={found.kept.name}
                  validate={(name) => (name.trim() ? undefined : 'Give it a name')}
                  onSave={(name) => change.mutateAsync({ name: name.trim() }).then(() => undefined)}
                />
                <KeptLine kept={found.kept} timezone={timezone} />
                <AgentVerdict about={`portfolio:${found.kept.id}`} />
                {change.error && <Alert tone="danger" role="alert"><AlertDescription>{describe(change.error)}</AlertDescription></Alert>}
              </div>
              <PortfolioRead read={found} />
            </>
          )}
        </QueryState>
      )}
      {doing === 'account' && whole && <AccountDialog kept={whole.kept} revision={whole.revision} onClose={() => setDoing(null)} />}
      <ConfirmAction
        open={doing === 'remove'}
        title="Remove this portfolio"
        description="Its members’ configurations and their runs stay. A forward check that judges it goes on."
        warning="Nothing that trades changes."
        gesture="button"
        confirmLabel="Remove it"
        pending={remove.isPending}
        error={remove.error}
        onConfirm={() => remove.mutate()}
        onClose={() => setDoing(null)}
      />
      {subject && <AgentSheet subject={subject} />}
    </>
  )
}
