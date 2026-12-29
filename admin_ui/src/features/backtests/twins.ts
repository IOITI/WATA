// A run with and without a rule of its own (internal/admin/twins), in words. Pure.

import { formatDay, formatMoney, formatNumber, formatPercent } from 'ioiti-ui'

import type { BacktestRun, BacktestRunListed, OpenExperimentBody, OwnRule, RuleOffered, SwitchedRule, TwinAlone, TwinFigures, TwinRow, TwinsBeside, TwinSide } from '@/lib/types'

import { valuesSaid } from './ownRules'

export const twinPath = (base: string, twin: string): string => `/backtests/${encodeURIComponent(base)}/twins/${encodeURIComponent(twin)}`

const several = (count: number, thing: string, things = `${thing}s`) => `${formatNumber(count)} ${count === 1 ? thing : things}`

/** A finished run made by itself, which can be made again with a rule put on or taken off: the server says the same. */
export function switchable(run: BacktestRun): boolean {
  return run.kind === 'run' && run.status.state === 'done' && !run.paper && !run.stress_of && !run.noise_of && !run.model_check_of && !run.forward_of
    && !run.calibrated_of && !run.decomposes
}

/** What a twin is, beside the run it was made from. */
export function twinTitle(switched: Pick<SwitchedRule, 'rule' | 'as'>): string {
  if (switched.as === 'harsher') return 'Every fill paid at its limit'
  if (switched.rule === 'two_parts') return switched.as === 'on' ? 'Sold in two parts' : 'Sold whole'
  return switched.as === 'on' ? 'Bought with a limit' : 'Bought at the market'
}

/** The names of the two sides: the one with the rule, and the one without. */
export function sideNames(beside: Pick<SwitchedRule, 'rule' | 'as'>): { with: string; without: string } {
  if (beside.as === 'harsher') return { with: 'Paid at the limit', without: 'At the live price' }
  return beside.rule === 'two_parts' ? { with: 'In two parts', without: 'Sold whole' } : { with: 'With the limit', without: 'At the market' }
}

/** What each button asks for, the rule on or off as the run has it. */
export function offerLabel(offer: Pick<RuleOffered, 'rule' | 'on'>): string {
  if (offer.rule === 'two_parts') return offer.on ? 'Sell it whole' : 'Sell in two parts…'
  return offer.on ? 'Buy at the market' : 'Buy with a limit…'
}

/** A twin in the list of a run's: its rule's values, and what it made beside the run. */
export function twinSaid(twin: BacktestRunListed): string {
  const { switched, headline } = twin
  const said = switched && switched.as !== 'off' ? valuesSaid(switched.rule, switched.values) : ''
  const made = headline?.total_percent !== null && headline?.total_percent !== undefined ? `It made ${formatPercent(headline.total_percent, true)} in ${several(headline.trades ?? 0, 'trade')}.` : ''
  return [said, made].filter(Boolean).join(' ')
}

/** An experiment to count a twin in: what it expects of the rule is the operator's to say. */
export function twinExperiment(rule: OwnRule, name: string): OpenExperimentBody {
  return {
    title: `${rule === 'two_parts' ? 'Exits in two parts' : 'A limit at the entry'} on ${name}`.slice(0, 200),
    hypothesis: '',
    family: rule === 'two_parts' ? 'exits-in-two-parts' : 'entry-limit',
    plan: '',
    motivated_by: [],
  }
}

// ── the two side by side ──

export interface SideLine {
  label: string
  side: TwinSide
}

/** The two runs, the one with the rule first. */
export function sideLines(beside: Pick<TwinsBeside, 'rule' | 'as' | 'with' | 'without'>): SideLine[] {
  const names = sideNames(beside)
  return [{ label: names.with, side: beside.with }, { label: names.without, side: beside.without }]
}

/** What the days say of the rule: how many did better, how sure that is, and how many of them parted ways. */
export function daysSentences(days: TwinFigures['days'], beside: Pick<SwitchedRule, 'rule' | 'as'>): string[] {
  const names = sideNames(beside)
  const said = [
    `Of ${several(days.days, 'session')}, ${formatNumber(days.better_days)} did better ${names.with.toLowerCase()} and ${formatNumber(days.worse_days)} worse${
      days.mean_difference !== null ? `: ${formatPercent(days.mean_difference, true)} a session on average` : ''}.`,
  ]
  if (days.verdict === 'too_few') said.push('Too few sessions to say more.')
  else if (days.interval) {
    const range = `Its days drawn again, the difference is between ${formatPercent(days.interval[0], true)} and ${formatPercent(days.interval[1], true)} nine times out of ten`
    said.push(`${range}: ${{ ahead: 'better, beyond chance.', behind: 'worse, beyond chance.', even: 'chance alone could make it.' }[days.verdict]}`)
  }
  if (days.parted > 0) {
    said.push(`${several(days.parted, 'session')} parted ways: a trade of one run was no longer there in the other, so what followed is compared by day alone.`)
  }
  return said
}

const more = (value: number) => (value < 0 ? 'less' : 'more')
/** A difference of results, in points: "2.06 points more". */
const pointsSaid = (points: number | null) => `${formatNumber(Math.abs(points ?? 0), 2)} points ${more(points ?? 0)}`
const eurosSaid = (euros: number) => `${formatMoney(Math.abs(euros), 'EUR')} ${more(euros)}`

/** Where selling in two parts helped, and where it cost. */
export function partsSentences(trades: TwinFigures['trades']): string[] {
  const { in_two_parts: sold, helped, cost } = trades
  if (!sold || !helped || !cost) return []
  if (sold.trades === 0) return ['No trade of both runs was sold in two parts.']
  const said = [
    `${several(sold.trades, 'trade')} of both runs ${sold.trades === 1 ? 'was' : 'were'} sold in two parts: ${eurosSaid(sold.euros)} in all than sold whole.`,
  ]
  if (helped.trades > 0) said.push(`It helped on ${formatNumber(helped.trades)}, where the price came back: ${pointsSaid(helped.points)} each.`)
  if (cost.trades > 0) said.push(`It cost on ${formatNumber(cost.trades)}, where the price went on: ${pointsSaid(cost.points)} each.`)
  return said
}

const aloneSaid = (made: TwinAlone) => `${formatPercent(made.percent, true)} each, ${formatNumber(made.won)} won and ${formatNumber(made.lost)} lost`

/** What a limit left out, and what it paid less. */
export function limitSentences(trades: TwinFigures['trades'], as: SwitchedRule['as']): string[] {
  const said: string[] = []
  if (as !== 'harsher' && trades.left_out) {
    said.push(
      trades.left_out.trades === 0
        ? 'It left out no trade that the other run made.'
        : `It left out ${several(trades.left_out.trades, 'trade')} that the other run made: ${aloneSaid(trades.left_out)}, ${formatMoney(trades.left_out.euros, 'EUR')} in all.`,
    )
  }
  if (trades.both.trades > 0) {
    const price = trades.price
    const apart = price ? formatPercent(Math.abs(price.less_percent), false) : ''
    const paid = !price ? '' : apart === formatPercent(0, false) ? ', at the same price on average' : `, bought ${apart} ${price.less_percent > 0 ? 'cheaper' : 'dearer'} on average`
    said.push(`${several(trades.both.trades, 'trade')} ${trades.both.trades === 1 ? 'was' : 'were'} made both ways${paid}: ${pointsSaid(trades.both.points)} each, ${eurosSaid(trades.both.euros)} in all.`)
    said.push('A trade bought at one price may still be sold at another moment: what the day made before it moves where the day’s target and loss limit are.')
  }
  return said
}

/**
 * Whether the entries that a limit left out were better than those it kept, before any exit: counted over the horizons with
 * enough of both, none of them picked.
 */
export function leftOutSentence(edge: NonNullable<TwinFigures['edge']>): string {
  const most = Math.max(0, ...edge.horizons.map((row) => row.left_out.signals))
  const read = edge.horizons.filter((row) => Math.min(row.kept.signals, row.left_out.signals) >= edge.least)
  if (most === 0) return 'It left out no entry whose move is known.'
  if (read.length === 0) return `${several(most, 'entry', 'entries')} left out with a known move: too few to say what they were worth, which takes ${edge.least} on each side.`
  const better = read.filter((row) => (row.left_out.mean_bp ?? 0) > (row.kept.mean_bp ?? 0)).length
  const at = better === read.length ? `At all ${several(read.length, 'horizon')} below` : `At ${better} of the ${several(read.length, 'horizon')} below`
  if (better * 2 > read.length) return `${at}, the entries it left out moved further their way than those it kept: the limit misses the better ones.`
  if (better === 0) return `At none of the ${several(read.length, 'horizon')} below did the entries it left out move further their way than those it kept: it leaves out the weaker ones.`
  return `${at}, the entries it left out moved further their way than those it kept: it does not choose between them.`
}

/** What the days left out of the second reading are. */
export function withoutDaysSaid(days: readonly string[]): string {
  return days.length === 1 ? `Without ${formatDay(days[0])}, which gave the idea` : `Without the ${days.length} days that gave the idea`
}

const GROUP: Record<TwinRow['group'], string> = { both: 'Both', left_out: 'Left out', after: 'After the day parted' }
export const groupLabel = (row: TwinRow): string => GROUP[row.group]

/** The trades worth reading first: those that the rule changed, or left out, the largest first; not those after a day parted. */
export function changedMost(rows: readonly TwinRow[]): TwinRow[] {
  const size = (row: TwinRow) => Math.abs(row.points ?? (row.without ?? row.with)?.percent ?? 0)
  return rows.filter((row) => row.group === 'left_out' || (row.group === 'both' && size(row) > 0)).sort((a, b) => size(b) - size(a))
}
