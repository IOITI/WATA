// Several configurations read together, whether they are kept as a portfolio or only tried: whether it can be believed, what
// they make together beside each of them alone, whether they lose on the same days, and on which kinds of sessions.

import {
  Alert,
  AlertDescription,
  Badge,
  CheckIcon,
  CheckList,
  cn,
  EmptyState,
  formatDay,
  formatMoney,
  formatNumber,
  formatPercent,
  Hint,
  Panel,
  SignedValue,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeaderCell,
  TableRow,
  TextLink,
} from 'ioiti-ui'
import type { BadgeTone, CheckState } from 'ioiti-ui'
import { Layers2 } from 'lucide-react'
import { useMemo } from 'react'

import { CompareCurvesChart, CurvesLegend } from '@/components/charts/PerformanceCharts'
import { configurationHref } from '@/features/backtests/configurations'
import { SHAPE_LABELS } from '@/features/marketDays/marketDays'
import { SessionsPanel } from '@/features/marketDays/SessionsPanel'
import type { PortfolioMember, PortfolioPair, PortfolioRead as Read } from '@/lib/types'

import {
  againstSentences,
  cashSaid,
  copiesSentence,
  correlationSaid,
  limitSentence,
  memberNames,
  overlapSentence,
  portfolioCurves,
  rangeSentence,
  sessionsSentence,
  smootherSentence,
  standingLines,
  whenLostSentence,
} from './portfolios'

const STANDING: Record<CheckState, { tone: BadgeTone; label: string }> = {
  pass: { tone: 'success', label: 'Passes its checks' },
  open: { tone: 'neutral', label: 'Not checked whole' },
  fail: { tone: 'danger', label: 'Fails its checks' },
}

/** The checks that say more further down the page. */
const PART: Record<string, string> = {
  sample: '#together', members: '#together', smoother: '#together', worth: '#together', apart: '#apart', motivated: '#motivated', recorded: '#together',
}

function MemberBadges({ member, best }: { member: PortfolioMember; best: boolean }) {
  const standing = member.standing && STANDING[member.standing]
  return (
    <>
      {best && <Badge tone="neutral" variant="outline">Best alone</Badge>}
      {standing && <TextLink href={`/backtests/${member.run}#verdict`}><Badge tone={standing.tone}>{standing.label}</Badge></TextLink>}
      {member.modelled && <Badge tone="warning" variant="outline">Made-up turbos</Badge>}
      {member.stale && (
        <Hint content="Its newest run was made with older backtest code">
          <Badge tone="neutral" variant="outline">Older code</Badge>
        </Hint>
      )}
    </>
  )
}

function Standings({ read }: { read: Read }) {
  return (
    <Table aria-label="Together, and each alone" density="compact">
      <TableHead>
        <TableRow>
          <TableHeaderCell>On the whole account</TableHeaderCell>
          <TableHeaderCell numeric>All sessions</TableHeaderCell>
          <TableHeaderCell numeric>Worst fall</TableHeaderCell>
          <TableHeaderCell numeric>Won</TableHeaderCell>
          <TableHeaderCell numeric>Lost</TableHeaderCell>
          <TableHeaderCell numeric>Lost in a row</TableHeaderCell>
          <TableHeaderCell numeric>Worst session</TableHeaderCell>
        </TableRow>
      </TableHead>
      <TableBody>
        {standingLines(read).map(({ id, label, under, standing, member, best }) => (
          <TableRow key={id} className={cn(!member && 'font-medium')}>
            <TableCell>
              <span className="flex flex-wrap items-center gap-x-2 gap-y-1">
                {member ? <TextLink href={configurationHref(member.configuration)}>{label}</TextLink> : label}
                {member && <MemberBadges member={member} best={best} />}
              </span>
              <span className="block text-xs font-normal text-muted-foreground">{under}{member && `, ${formatNumber(member.trades)} trades`}</span>
            </TableCell>
            <TableCell numeric><SignedValue value={standing.total_percent} kind="percent" /></TableCell>
            <TableCell numeric>{formatPercent(standing.worst_drawdown, true)}</TableCell>
            <TableCell numeric>{formatNumber(standing.won)}</TableCell>
            <TableCell numeric>{formatNumber(standing.lost)}</TableCell>
            <TableCell numeric>{formatNumber(standing.losing_run)}</TableCell>
            <TableCell numeric>{formatPercent(standing.worst_session, true)}</TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  )
}

function Together({ read }: { read: Read }) {
  const name = memberNames(read.members)
  const said = [
    smootherSentence(read),
    ...(read.against_best && read.best ? againstSentences(read.against_best, name(read.best)) : []),
    rangeSentence(read),
    read.portfolio && `${formatMoney(read.capital, 'EUR')} would have become ${formatMoney(read.portfolio.final, 'EUR')}.`,
    cashSaid(read.members),
  ].filter((sentence): sentence is string => !!sentence)
  return (
    <div className="flex flex-col gap-4">
      <Standings read={read} />
      <ul className="flex flex-col gap-1.5 text-sm">{said.map((sentence) => <li key={sentence}>{sentence}</li>)}</ul>
      <p className="text-sm text-muted-foreground">
        {sessionsSentence(read)} Each member’s day is what its own run made of the account it held that morning, on its share. A small share of a small account buys fewer whole turbos than that run did.
      </p>
    </div>
  )
}

function Curves({ read }: { read: Read }) {
  const curves = useMemo(() => portfolioCurves(read), [read])
  return (
    <div className="flex flex-col gap-3">
      <CurvesLegend curves={curves} />
      <CompareCurvesChart curves={curves} />
    </div>
  )
}

function Pair({ pair, name }: { pair: PortfolioPair; name: (configuration: string) => string }) {
  const [one, other] = pair.members
  const together = correlationSaid(pair.correlation)
  return (
    <section aria-label={`${name(one)} and ${name(other)}`} className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center gap-2 text-sm">
        <h3 className="font-medium">{name(one)} and {name(other)}</h3>
        <Badge tone={together.tone}>{together.label}</Badge>
        {pair.copies.near && <Badge tone="danger">Near copies</Badge>}
        <Hint content="The correlation of their sessions: 1, they move together; 0, not at all; −1, opposite ways. Not known under ten sessions.">
          <span className="text-muted-foreground underline decoration-dotted underline-offset-4">
            {pair.correlation === null ? 'Correlation not known' : `Correlation ${formatNumber(pair.correlation, 2)}`}
          </span>
        </Hint>
      </div>
      <ul className="flex flex-col gap-1.5 text-sm">
        {pair.when_lost.map((when) => <li key={when.of}>{whenLostSentence(when, name)}</li>)}
        <li>{copiesSentence(pair.copies)}</li>
        <li>{overlapSentence(pair.overlap)}</li>
      </ul>
      {pair.by_shape.length > 0 && (
        <Table aria-label={`Sessions lost by ${name(one)} and ${name(other)}, by shape`} density="tight">
          <TableHead>
            <TableRow>
              <TableHeaderCell>Sessions</TableHeaderCell>
              <TableHeaderCell numeric>How many</TableHeaderCell>
              <TableHeaderCell numeric>{name(one)} lost</TableHeaderCell>
              <TableHeaderCell numeric>{name(other)} lost</TableHeaderCell>
              <TableHeaderCell numeric>Both lost</TableHeaderCell>
            </TableRow>
          </TableHead>
          <TableBody>
            {pair.by_shape.map((row) => (
              <TableRow key={row.kind}>
                <TableCell>{SHAPE_LABELS[row.kind]}</TableCell>
                <TableCell numeric>{row.sessions}</TableCell>
                <TableCell numeric>{row.lost[0]}</TableCell>
                <TableCell numeric>{row.lost[1]}</TableCell>
                <TableCell numeric>{row.lost_both}</TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      )}
    </section>
  )
}

function Limit({ limit, read }: { limit: NonNullable<Read['shared_limit']>; read: Read }) {
  return (
    <Panel title="One day limit for all of them" description="Their trades merged in the order they opened: once the account’s day reaches the limit, those opened after it are left out.">
      <div className="flex flex-col gap-3 text-sm">
        <p>{limitSentence(limit, read.portfolio)}</p>
        {limit.stopped.length > 0 && (
          <p className="text-muted-foreground">
            Cut short: {limit.stopped.slice(-6).map((day) => `${formatDay(day.day)} at ${formatPercent(day.made, true)}`).join('; ')}
            {limit.stopped.length > 6 ? `; and ${limit.stopped.length - 6} before` : ''}.
          </p>
        )}
        <div>
          <Hint content={limit.assumed.said}><Badge tone="warning" variant="outline">{limit.assumed.name}</Badge></Hint>
        </div>
      </div>
    </Panel>
  )
}

export function PortfolioRead({ read }: { read: Read }) {
  const name = memberNames(read.members)
  if (!read.portfolio || !read.by_shape || !read.by_size) {
    return <EmptyState icon={<Layers2 />} title="No session in common" description="No session was tested by all of them: run them on the same days to read them together." />
  }
  const without = read.without_motivating
  return (
    <>
      <Panel bar title="Can it be believed?" description="What a portfolio is held to: enough sessions, members that hold alone, and an account it makes smoother.">
        <div className="flex flex-col gap-4">
          <p className="flex items-start gap-2 text-sm font-medium">
            <CheckIcon state={read.judged.verdict.tone} named={false} />
            {read.judged.verdict.sentence}
          </p>
          <CheckList checks={read.judged.checks} label="Checks" hrefOf={(check) => PART[check.id] ?? '#together'} className="md:grid-cols-2" />
        </div>
      </Panel>
      {read.assumed.length > 0 && (
        <Alert tone="warning">
          <AlertDescription>{read.assumed.map((model) => `${model.name}: ${model.said}`).join(' ')}</AlertDescription>
        </Alert>
      )}
      <Panel id="together" title="Together, and each alone" description="Each session applied on the one before, in percent of the account.">
        <Together read={read} />
      </Panel>
      <Panel expandable title="Session after session" description="In percent, each session applied on the one before.">
        <Curves read={read} />
      </Panel>
      <Panel id="apart" title="Do they lose on the same days?" description="Two strategies that lose together are one strategy, twice as large.">
        <div className="flex flex-col gap-6">
          {read.pairs.map((pair) => <Pair key={pair.members.join()} pair={pair} name={name} />)}
        </div>
      </Panel>
      <SessionsPanel
        title="On which sessions"
        description="Whether one makes something of the sessions that the others lose."
        one="strategy"
        several="strategies"
        corner="Strategy"
        columns={[{ id: 'portfolio', label: 'Together' }, ...read.members.map((member) => ({ id: member.configuration, label: member.name }))]}
        byShape={read.by_shape}
        bySize={read.by_size}
        byDay={read.by_day.map((day) => ({ ...day, values: [day.made, ...day.members] }))}
      />
      {read.shared_limit && <Limit limit={read.shared_limit} read={read} />}
      {without && (
        <Panel id="motivated" title="Without the days it came from" description="The sessions that gave the idea are left out: a result that needs them is not believed.">
          <p className="text-sm">
            Without {without.left_out} session{without.left_out === 1 ? '' : 's'}, it made {formatPercent(without.portfolio.total_percent, true)} with a worst fall of{' '}
            {formatPercent(without.portfolio.worst_drawdown, true)}; {name(without.best)} alone, {formatPercent(without.alone.total_percent, true)} and{' '}
            {formatPercent(without.alone.worst_drawdown, true)}.
          </p>
        </Panel>
      )}
    </>
  )
}
