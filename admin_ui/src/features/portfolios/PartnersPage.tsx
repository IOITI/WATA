// Backtests › Portfolios › Partners: which configurations would complement one (GET /api/portfolios/partners), ranked by
// what they made of the sessions it did not win, or of those noted with a cause. The later sessions chose nothing, and are
// shown beside; how many were looked at is said with them.

import { useQuery } from '@tanstack/react-query'
import {
  Alert,
  AlertDescription,
  AlertTitle,
  Badge,
  Button,
  ButtonLink,
  Checkbox,
  EmptyState,
  formatDay,
  formatNumber,
  formatPercent,
  Hint,
  PageHeader,
  Panel,
  QueryState,
  ShowMore,
  SignedValue,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeaderCell,
  TableRow,
  TextLink,
  useToast,
} from 'ioiti-ui'
import { Users } from 'lucide-react'
import { useId, useState } from 'react'
import { useSearchParams } from 'react-router'

import { NotFoundState } from '@/components/NotFoundState'
import { HypothesisDialog } from '@/features/agent/HypothesisDialog'
import { useSession } from '@/features/auth/auth-context'
import { configurationHref } from '@/features/backtests/configurations'
import { BacktestsDisabled } from '@/features/backtests/parts'
import { CAUSES } from '@/features/failures/failures'
import { SHAPE_LABELS } from '@/features/marketDays/marketDays'
import { api, isNotFound } from '@/lib/api'
import type { DayCause, PartnerRow, Partners, PartnerSessions } from '@/lib/types'

import { correlationSaid, evenShares, halfSentence, heldLater, memberNames, pairDraft, PARTNERS_NOT_FOUND, PORTFOLIOS_KEY, PORTFOLIOS_PATH, rankedOnSentence, screenedSentence, tryPath } from './portfolios'

const ROWS_SHOWN = 10

function Sessions({ of }: { of: PartnerSessions }) {
  if (of.sessions === 0) return <TableCell numeric className="text-muted-foreground">—</TableCell>
  return (
    <TableCell numeric className="whitespace-nowrap">
      <SignedValue value={of.mean} kind="percent" /> a session
      <span className="block text-xs text-muted-foreground">
        {of.won} won, {of.lost} lost of {of.sessions}{of.idle > 0 ? `, ${of.idle} not traded` : ''}
      </span>
    </TableCell>
  )
}

function Row({ row, base, screened, onQueue }: { row: PartnerRow; base: Partners['base']; screened: number; onQueue: () => void }) {
  const held = heldLater(row)
  return (
    <TableRow>
      <TableCell className="min-w-60 whitespace-normal">
        <span className="flex flex-wrap items-center gap-x-2 gap-y-1">
          <TextLink href={configurationHref(row.configuration)} className="font-medium">{row.name}</TextLink>
          <Badge tone={held.tone}>{held.label}</Badge>
          {row.about.modelled && <Badge tone="warning" variant="outline">Made-up turbos</Badge>}
          {row.about.stale && <Badge tone="neutral" variant="outline">Older code</Badge>}
        </span>
        <span className="mt-1 block text-xs text-muted-foreground">
          {row.common} sessions in common, {formatDay(row.first, false)} to {formatDay(row.last, false)}
          {row.near.length > 0 && (
            <>
              {'; '}
              <Hint content={row.near.map((near) => `${near.name} (${near.why === 'input' ? 'one input away' : 'the same trades'})`).join('; ')}>
                <span className="underline decoration-dotted underline-offset-4">{row.near.length} like it</span>
              </Hint>
            </>
          )}
        </span>
      </TableCell>
      <Sessions of={row.earlier} />
      <Sessions of={row.later} />
      <TableCell numeric>
        <Hint content={`${correlationSaid(row.correlation).label}. ${row.copies.share_percent === null ? '' : `${formatPercent(row.copies.share_percent, false, 0)} of the entries are the same.`}`}>
          <span className="underline decoration-dotted underline-offset-4">{row.correlation === null ? '—' : formatNumber(row.correlation, 2)}</span>
        </Hint>
      </TableCell>
      <TableCell className="min-w-52 whitespace-normal text-xs">{halfSentence(row.later_half, base.name)}</TableCell>
      <TableCell>
        <div className="flex flex-col items-start gap-2">
          <ButtonLink href={tryPath({ members: evenShares([base.configuration, row.configuration]), screened })} size="sm" variant="outline">Try the two</ButtonLink>
          <Button size="sm" variant="outline" onClick={onQueue}>Add to the queue</Button>
        </div>
      </TableCell>
    </TableRow>
  )
}

function Ranked({ found, onQueue }: { found: Partners; onQueue: (row: PartnerRow) => void }) {
  const id = useId()
  const [all, setAll] = useState(false)
  const shown = all ? found.rows : found.rows.slice(0, ROWS_SHOWN)
  return (
    <>
      <Table id={id} aria-label="The candidates, the best first" density="compact">
        <TableHead>
          <TableRow>
            <TableHeaderCell>Configuration</TableHeaderCell>
            <TableHeaderCell numeric>{found.on.hypothesis_only ? 'On those sessions' : 'Earlier ones, which rank it'}</TableHeaderCell>
            <TableHeaderCell numeric>Later ones</TableHeaderCell>
            <TableHeaderCell numeric>Correlation</TableHeaderCell>
            <TableHeaderCell>Half and half, on every later session</TableHeaderCell>
            <TableHeaderCell>What to do with it</TableHeaderCell>
          </TableRow>
        </TableHead>
        <TableBody>
          {shown.map((row) => <Row key={row.configuration} row={row} base={found.base} screened={found.screened} onQueue={() => onQueue(row)} />)}
        </TableBody>
      </Table>
      {found.rows.length > ROWS_SHOWN && (
        <ShowMore shown={shown.length} total={found.rows.length} controls={id} onShowAll={() => setAll(true)} onShowFewer={() => setAll(false)} />
      )}
    </>
  )
}

function ByKind({ found }: { found: Partners }) {
  const name = memberNames(found.rows)
  return (
    <Table aria-label="Which sessions somebody wins" density="tight">
      <TableHead>
        <TableRow>
          <TableHeaderCell>Sessions</TableHeaderCell>
          <TableHeaderCell numeric>How many</TableHeaderCell>
          <TableHeaderCell numeric>Configurations that win them</TableHeaderCell>
          <TableHeaderCell>The best on them</TableHeaderCell>
        </TableRow>
      </TableHead>
      <TableBody>
        {found.by_kind.map((row) => (
          <TableRow key={row.kind}>
            <TableCell>{SHAPE_LABELS[row.kind]}</TableCell>
            <TableCell numeric>{row.sessions}</TableCell>
            <TableCell numeric>{row.ahead} of {row.of}</TableCell>
            <TableCell>{row.best ? <TextLink href={configurationHref(row.best)}>{name(row.best)}</TextLink> : 'Nobody: no portfolio of these mends them'}</TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  )
}

function Found({ found, cause, onQueue }: { found: Partners; cause: string | null; onQueue: (row: PartnerRow) => void }) {
  // Nothing was ranked: no table of nobody, only why.
  if (found.rows.length === 0) {
    return <EmptyState icon={<Users />} title="No candidate" description={screenedSentence(found) || 'No other configuration was backtested.'} />
  }
  return (
    <>
      {found.nobody && (
        <Alert tone="warning">
          <AlertTitle>Nobody makes anything of those sessions</AlertTitle>
          <AlertDescription>No configuration looked at wins there: a portfolio of them would not mend it.</AlertDescription>
        </Alert>
      )}
      {found.on.too_few && (
        <Alert tone="warning">
          <AlertDescription>{found.base.name} lost under five of the earlier sessions: too few to rank anybody on them.</AlertDescription>
        </Alert>
      )}
      <Panel bar title={cause ? `Who made something of “${cause}”` : 'Who makes something of the sessions it does not win'} description={`${rankedOnSentence(found, cause)} ${screenedSentence(found)}`}>
        <div className="flex flex-col gap-4">
          <Ranked found={found} onQueue={onQueue} />
          {found.copies_of_base.length > 0 && (
            <p className="text-sm text-muted-foreground">
              The same trades as {found.base.name}: {found.copies_of_base.map((copy) => `${copy.name} (${formatPercent(copy.share_percent, false, 0)})`).join(', ')}.
            </p>
          )}
        </div>
      </Panel>
      {found.by_kind.length > 0 && (
        <Panel title="By kind of session" description={`The sessions ${found.base.name} did not win, by the shape they had once closed.`}>
          <ByKind found={found} />
        </Panel>
      )}
    </>
  )
}

export function PartnersPage() {
  const { backtests_enabled: enabled } = useSession()
  const toast = useToast()
  const [params, setParams] = useSearchParams()
  const [filing, setFiling] = useState<PartnerRow | null>(null)
  const asked = { base: params.get('base'), about: params.get('about'), cause: params.get('cause'), made_up: params.get('made_up') === 'true' }
  const query = useQuery({ queryKey: [...PORTFOLIOS_KEY, 'partners', asked], queryFn: () => api.partners(asked), enabled })
  if (isNotFound(query.error)) return <NotFoundState {...PARTNERS_NOT_FOUND} />
  const found = query.data
  const cause = asked.cause && asked.cause in CAUSES ? CAUSES[asked.cause as DayCause].label : null
  const setMadeUp = (on: boolean) => {
    const next = new URLSearchParams(params)
    if (on) next.set('made_up', 'true')
    else next.delete('made_up')
    setParams(next, { replace: true })
  }
  return (
    <>
      <PageHeader
        title="Partners"
        description={found ? `Which configurations would complement ${found.base.name}, on one account.` : 'Which configurations would complement another, on one account.'}
        parents={found && [{ label: found.base.name, href: configurationHref(found.base.configuration) }]}
        actions={<ButtonLink href={PORTFOLIOS_PATH} size="sm" variant="outline">The portfolios</ButtonLink>}
      />
      {!enabled ? <BacktestsDisabled /> : (
        <div className="flex flex-col gap-6">
          <Checkbox checked={asked.made_up} onChange={(event) => setMadeUp(event.target.checked)} label="Those run on made-up turbos too" />
          <QueryState query={query} className="flex flex-col gap-6">
            {(shown) => <Found found={shown} cause={cause} onQueue={setFiling} />}
          </QueryState>
        </div>
      )}
      {found && filing && (
        <HypothesisDialog
          initial={pairDraft(found, filing, cause)}
          onClose={() => setFiling(null)}
          onFiled={() => toast({ title: 'In the research queue', description: 'The autopilot tries it in its turn, while it is on.' })}
        />
      )}
    </>
  )
}
