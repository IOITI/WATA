// Several configurations on one account (internal/admin/portfolio), in words and as its charts and addresses take it. Pure.

import { formatDay, formatNumber, formatPercent } from 'ioiti-ui'
import type { BadgeTone, MultiSelectOption } from 'ioiti-ui'

import { compareColor, MAX_COMPARED } from '@/components/charts/compare'
import type { NamedCurve } from '@/components/charts/PerformanceCharts'
import type { PartnersAsked } from '@/lib/api'
import type {
  BacktestConfiguration,
  PartnerRow,
  Partners,
  PortfolioAgainst,
  PortfolioAsked,
  PortfolioListed,
  PortfolioMember,
  PortfolioPair,
  PortfolioRead,
  PortfolioStanding,
  QueueDraft,
} from '@/lib/types'

export const PORTFOLIOS_PATH = '/backtests/portfolios'
export const PORTFOLIOS_KEY = ['portfolios'] as const
export const portfolioPath = (id: string): string => `${PORTFOLIOS_PATH}/${encodeURIComponent(id)}`

/** Two members at least, and as many as there are colours to draw them in. */
export const LEAST_MEMBERS = 2
export const MOST_MEMBERS = MAX_COMPARED
const USUAL_CAPITAL = 1000

/** Whether a candidate, or a try of an experiment, is a portfolio rather than a run. */
export const isPortfolio = (id: string | null | undefined): boolean => /^p[0-9a-f]{8}$/.test(id ?? '')

const several = (count: number, thing: string, things = `${thing}s`) => `${formatNumber(count)} ${count === 1 ? thing : things}`
const signed = (value: number | null | undefined) => formatPercent(value, true)
/** A share or a limit, as it was typed: 50 %, 33.33 %. */
export const sharePercent = (value: number) => formatPercent(value, false, Number.isInteger(value) ? 0 : 2)

// ── what is tried, as an address holds it ──

export interface Tried extends Required<Omit<PortfolioAsked, 'capital'>> {
  capital: number
  /** How many candidates it was chosen among. */
  screened: number
}

const CONFIGURATION = /^[0-9a-f]{12}$/

function numberIn(params: URLSearchParams, name: string): number | null {
  const text = params.get(name)
  const value = Number(text)
  return text && Number.isFinite(value) && value > 0 ? value : null
}

/** Even shares, in whole hundredths of a percent, the last one taking what is left of the whole. */
export function evenShares(configurations: readonly string[]): Tried['members'] {
  const each = Math.floor(10_000 / Math.max(1, configurations.length))
  return configurations.map((configuration, index) => ({
    configuration, share: (index === configurations.length - 1 ? 10_000 - each * index : each) / 100,
  }))
}

/** What an address tries: a word that is no member is left out, and members without a share share evenly. */
export function triedIn(params: URLSearchParams): Tried {
  const words = (params.get('members') ?? '').split(',').map((word) => word.split(':'))
  const members = words
    .filter(([configuration], index) => CONFIGURATION.test(configuration) && words.findIndex(([other]) => other === configuration) === index)
    .slice(0, MOST_MEMBERS)
    .map(([configuration, share]) => ({ configuration, share: Number(share) }))
  const said = members.length > 0 && members.every((member) => member.share > 0)
  return {
    members: said ? members : evenShares(members.map((member) => member.configuration)),
    capital: numberIn(params, 'capital') ?? USUAL_CAPITAL,
    loss_percent: numberIn(params, 'loss'),
    target_percent: numberIn(params, 'target'),
    experiment: params.get('experiment'),
    screened: Math.floor(numberIn(params, 'screened') ?? 0),
  }
}

export function triedParams(tried: Partial<Tried> & Pick<Tried, 'members'>): URLSearchParams {
  const params = new URLSearchParams()
  if (tried.members.length > 0) params.set('members', tried.members.map((member) => `${member.configuration}:${member.share}`).join(','))
  if (tried.capital && tried.capital !== USUAL_CAPITAL) params.set('capital', String(tried.capital))
  if (tried.loss_percent) params.set('loss', String(tried.loss_percent))
  if (tried.target_percent) params.set('target', String(tried.target_percent))
  if (tried.experiment) params.set('experiment', tried.experiment)
  if (tried.screened) params.set('screened', String(tried.screened))
  return params
}

export function tryPath(tried: Partial<Tried> & Pick<Tried, 'members'>): string {
  const params = triedParams(tried).toString()
  return `${PORTFOLIOS_PATH}/try${params ? `?${params}` : ''}`
}

export function partnersPath(asked: PartnersAsked): string {
  const params = new URLSearchParams()
  for (const name of ['base', 'about', 'cause'] as const) if (asked[name]) params.set(name, asked[name])
  if (asked.made_up) params.set('made_up', 'true')
  return `${PORTFOLIOS_PATH}/partners?${params}`
}

/** The configurations that can be chosen: those with a finished run of one combination, and what an address names already. */
export function offeredConfigurations(
  items: readonly Pick<BacktestConfiguration, 'id' | 'name' | 'kind' | 'latest'>[],
  members: Tried['members'],
): MultiSelectOption[] {
  const offered = items
    .filter((item) => item.kind === 'run' && item.latest?.status.state === 'done' && !item.latest.decomposes)
    .map((item) => ({ value: item.id, label: item.name, description: item.latest ? `${formatDay(item.latest.from, false)} to ${formatDay(item.latest.to, false)}` : undefined }))
  const known = new Set(offered.map((one) => one.value))
  return [...offered, ...members.filter((member) => !known.has(member.configuration)).map((member) => ({ value: member.configuration, label: member.configuration }))]
}

/** Why what is tried cannot be read. */
export function triedProblem(members: Tried['members']): string | null {
  if (members.length < LEAST_MEMBERS) return `Choose ${LEAST_MEMBERS} configurations at least`
  if (members.some((member) => !(member.share > 0 && member.share <= 100))) return 'Each share is over 0 % and 100 % at most'
  if (shared(members) > 100.000001) return `The shares come to ${sharePercent(Math.round(shared(members) * 100) / 100)}: over the whole account`
  return null
}

const shared = (members: Tried['members']) => members.reduce((sum, member) => sum + member.share, 0)

/** What the shares leave out of the account. */
export function cashSaid(members: Tried['members']): string | null {
  const left = 100 - shared(members)
  return left > 0.05 ? `${sharePercent(Math.round(left * 100) / 100)} of the account stays in cash.` : null
}

// ── what they make together ──

/** A member's name by its id. */
export function memberNames(members: readonly Pick<PortfolioMember, 'configuration' | 'name'>[]): (configuration: string) => string {
  const names = new Map(members.map((member) => [member.configuration, member.name]))
  return (configuration) => names.get(configuration) ?? configuration
}

export interface StandingLine {
  id: string
  label: string
  /** Its share of the account, or what it is. */
  under: string
  standing: PortfolioStanding
  member: PortfolioMember | null
  best: boolean
}

/** The portfolio first, then each member alone on the whole account. */
export function standingLines(read: Pick<PortfolioRead, 'portfolio' | 'members' | 'best'>): StandingLine[] {
  const members = read.members.map((member) => ({
    id: member.configuration, label: member.name, under: `${sharePercent(member.share)} of the account in it`,
    standing: member.alone, member, best: member.configuration === read.best,
  }))
  if (!read.portfolio) return members
  return [{ id: 'portfolio', label: 'Together', under: 'Shares put back each morning', standing: read.portfolio, member: null, best: false }, ...members]
}

/** What the sessions say of the portfolio beside its best member alone. */
export function againstSentences(against: PortfolioAgainst, best: string): string[] {
  const said = [
    `${signed(against.portfolio_percent)} together, ${signed(against.best_percent)} with ${best} alone on the whole account. Of ${several(against.days, 'session')}, ${formatNumber(against.better_days)} did better together and ${formatNumber(against.worse_days)} worse.`,
  ]
  if (against.verdict === 'too_few') said.push('Too few sessions to say more.')
  else if (against.interval) {
    const range = `Its sessions drawn again, the difference is between ${signed(against.interval[0])} and ${signed(against.interval[1])} a session nine times out of ten`
    said.push(`${range}: ${{ ahead: 'better, beyond chance.', behind: 'worse, beyond chance.', even: 'chance alone could make it.' }[against.verdict]}`)
  }
  return said
}

/** What it is for, in one sentence: how much shallower it falls than its best member, and what that costs. */
export function smootherSentence(read: Pick<PortfolioRead, 'portfolio' | 'members' | 'best'>): string | null {
  const best = read.members.find((member) => member.configuration === read.best)
  if (!read.portfolio || !best) return null
  const fall = `Its worst fall is ${formatPercent(read.portfolio.worst_drawdown, true)}, against ${formatPercent(best.alone.worst_drawdown, true)} for ${best.name} alone`
  const lost = `${several(read.portfolio.lost, 'session')} lost, against ${formatNumber(best.alone.lost)}`
  return `${fall}, with ${lost}.`
}

export function rangeSentence(read: Pick<PortfolioRead, 'range' | 'sessions'>): string | null {
  if (!read.range) return null
  return `Its ${several(read.sessions, 'session')} drawn again, the total falls between ${signed(read.range[0])} and ${signed(read.range[1])} nine times out of ten.`
}

/** What is left out of the sessions read. */
export function sessionsSentence(read: Pick<PortfolioRead, 'sessions' | 'first' | 'last' | 'locked' | 'partial'>): string {
  if (read.sessions === 0) return 'No session that all of them tested.'
  const period = read.first && read.last ? `, from ${formatDay(read.first)} to ${formatDay(read.last)}` : ''
  const said = [`${several(read.sessions, 'session')} that all of them tested${period}. A session one of them did not trade counts as 0 for it.`]
  if (read.locked > 0) said.push(`${several(read.locked, 'session')} of the lock box ${read.locked === 1 ? 'is' : 'are'} left out.`)
  if (read.partial > 0) said.push(`${several(read.partial, 'session')} ${read.partial === 1 ? 'was' : 'were'} recorded for less than ${read.partial === 1 ? 'its' : 'their'} trading hours.`)
  return said.join(' ')
}

// ── two of them beside one another ──

/** Whether two members lose together. */
export function correlationSaid(correlation: number | null): { label: string; tone: BadgeTone } {
  if (correlation === null) return { label: 'Not known', tone: 'neutral' }
  if (correlation > 0.5) return { label: 'They go together', tone: 'warning' }
  return correlation < -0.2 ? { label: 'They go opposite ways', tone: 'success' } : { label: 'They go apart', tone: 'success' }
}

/** Of the sessions that one lost, what the other made of them. */
export function whenLostSentence(when: PortfolioPair['when_lost'][number], name: (configuration: string) => string): string {
  if (when.lost === 0) return `${name(when.of)} lost no session of these.`
  const parts = [`won ${formatNumber(when.won)}`, `lost ${formatNumber(when.lost_too)}`]
  if (when.flat > 0) parts.push(`made nothing of ${formatNumber(when.flat)}`)
  if (when.idle > 0) parts.push(`did not trade ${formatNumber(when.idle)}`)
  return `Of the ${several(when.lost, 'session')} ${name(when.of)} lost, ${name(when.other)} ${parts.slice(0, -1).join(', ')} and ${parts.at(-1)}.`
}

export function overlapSentence(overlap: PortfolioPair['overlap']): string {
  if (overlap.same_percent === null || overlap.opposite_percent === null) return 'One of them held nothing on these sessions.'
  if (overlap.same_minutes === 0 && overlap.opposite_minutes === 0) return 'They never held a position at the same time.'
  const said = `They held the same way for ${formatPercent(overlap.same_percent, false, 0)} of the shorter one’s time in the market, and opposite ways for ${formatPercent(overlap.opposite_percent, false, 0)}.`
  return overlap.opposite_minutes > 0 ? `${said} Opposite ways, the account pays two spreads to stand still.` : said
}

export function copiesSentence(copies: PortfolioPair['copies']): string {
  if (copies.of === 0) return 'One of them made no trade on these sessions.'
  const said = `${formatNumber(copies.paired)} of ${several(copies.of, 'entry', 'entries')} are the same within a few minutes`
  return copies.near ? `${said}: near copies, which lose together.` : `${said}.`
}

// ── one day limit for all of them ──

export function limitSentence(limit: NonNullable<PortfolioRead['shared_limit']>, alone: PortfolioStanding | null): string {
  const what = [limit.loss_percent && `a loss of ${sharePercent(limit.loss_percent)}`, limit.target_percent && `a gain of ${sharePercent(limit.target_percent)}`]
    .filter(Boolean).join(' or ')
  if (limit.stopped.length === 0) return `No session reached ${what} of the account before its last trade: nothing would change.`
  return `The day ends for all of them at ${what} of the account: ${several(limit.stopped.length, 'session')} cut short, ${several(limit.trades_left_out, 'trade')} left out, ${signed(limit.portfolio.total_percent)} in all${alone ? ` instead of ${signed(alone.total_percent)}` : ''}, a worst fall of ${signed(limit.portfolio.worst_drawdown)}.`
}

// ── the chart ──

/** The portfolio in the colour of the text, then each member alone, compounded session by session. */
export function portfolioCurves(read: Pick<PortfolioRead, 'by_day' | 'members'>): NamedCurve[] {
  const curve = (made: (day: PortfolioRead['by_day'][number]) => number) => {
    let stands = 1
    return read.by_day.map((day) => {
      stands *= 1 + made(day) / 100
      return { day: day.day, value: (stands - 1) * 100 }
    })
  }
  return [
    { id: 'portfolio', name: 'Together', color: 'var(--foreground)', points: curve((day) => day.made) },
    ...read.members.map((member, index) => ({
      id: member.configuration, name: `${member.name}, alone`, color: compareColor(index), points: curve((day) => day.members[index] ?? 0),
    })),
  ]
}

// ── the list ──

/** A portfolio of the list in one line: what it made, and what its best member made alone. */
export function headlineSaid(item: Pick<PortfolioListed, 'headline' | 'why_not'>): string {
  if (item.why_not) return `It cannot be read: ${item.why_not}.`
  if (!item.headline?.portfolio || !item.headline.alone) return 'No session that all of them tested.'
  return `${several(item.headline.sessions, 'session')} together`
}

// ── partners ──

/** What the candidates are ranked on. */
export function rankedOnSentence(found: Pick<Partners, 'on' | 'base' | 'cause'>, cause: string | null): string {
  const { on, base } = found
  const which = on.cause && cause ? `the ${several(on.sessions, 'session')} noted “${cause}”` : `the ${several(on.sessions, 'session')} that ${base.name} did not win`
  if (on.sessions === 0) return on.cause ? `No session it tested was noted “${cause}”: there is nothing to rank on.` : `${base.name} won every session it traded: there is nothing to complement.`
  if (on.hypothesis_only) return `Ranked on ${which}. Under ten, none is kept apart to check the rank: what comes first is a hypothesis, and proves nothing.`
  return `Ranked on the earlier of ${which}, ${formatNumber(on.earlier)} of them. The later ones, shown beside, chose nothing.`
}

/** How many were looked at, and why some are not in the list. */
export function screenedSentence(found: Partners): string {
  const said = found.screened > 0 ? [`${several(found.screened, 'configuration')} looked at: the best of so many is partly luck.`] : []
  const copies = found.copies_of_base.length
  if (copies > 0) said.push(`${copies === 1 ? 'One takes' : `${formatNumber(copies)} take`} the same trades as ${found.base.name}, and ${copies === 1 ? 'complements' : 'complement'} nothing.`)
  if (found.too_short > 0) said.push(`${several(found.too_short, 'other has', 'others have')} under ${found.least_common} sessions in common with it.`)
  if (found.made_up_left_out > 0) said.push(`${several(found.made_up_left_out, 'other was', 'others were')} only run on made-up turbos, and ${found.made_up_left_out === 1 ? 'is' : 'are'} left out.`)
  return said.join(' ')
}

/** What half and half would have done to the account, on the sessions that chose nothing. */
export function halfSentence(half: PartnerRow['later_half'], base: string): string {
  if (half.sessions === 0) return 'No later session to read it on.'
  return `On the ${several(half.sessions, 'later session')}, half and half made ${signed(half.half.total_percent)} with a worst fall of ${signed(half.half.worst_drawdown)}; ${base} alone, ${signed(half.base.total_percent)} and ${signed(half.base.worst_drawdown)}.`
}

/** Whether the rank held on the sessions that did not make it. */
export function heldLater(row: Pick<PartnerRow, 'earlier' | 'later' | 'too_few'>): { label: string; tone: BadgeTone } {
  if (row.too_few) return { label: 'Too few to rank', tone: 'neutral' }
  if ((row.earlier.mean ?? 0) <= 0.05) return { label: 'Makes nothing there', tone: 'neutral' }
  if (row.later.sessions < 5 || row.later.mean === null) return { label: 'Too few later ones', tone: 'neutral' }
  return row.later.mean > 0.05 ? { label: 'Held later', tone: 'success' } : { label: 'Did not hold', tone: 'warning' }
}

/** A pair left to the research autopilot, its hypothesis written, its criteria and family the operator's. */
export function pairDraft(found: Pick<Partners, 'base' | 'screened' | 'on'>, row: PartnerRow, cause: string | null): QueueDraft {
  const on = cause ? `the sessions noted “${cause}”` : `the sessions ${found.base.name} does not win`
  return {
    title: `${row.name} beside ${found.base.name}`.slice(0, 120),
    hypothesis: `On one account, half in ${found.base.name} (${found.base.configuration}) and half in ${row.name} (${row.configuration}) falls less deep than ${found.base.name} alone, without making less, because the second makes something of ${on}.`.slice(0, 2000),
    family: 'portfolios',
    rationale: `Found among ${several(found.screened, 'configuration')}: ${signed(row.earlier.mean)} a session on ${several(row.earlier.sessions, 'earlier session')}, ${signed(row.later.mean)} on ${several(row.later.sessions, 'later one')}.`,
    motivated_by: [],
  }
}

export const PORTFOLIO_NOT_FOUND = {
  title: 'No such portfolio',
  description: 'No portfolio has this id: it may have been removed, or the address mistyped.',
  suggestions: [{ label: 'Portfolios', href: PORTFOLIOS_PATH, description: 'Every portfolio kept' }],
}

export const PARTNERS_NOT_FOUND = {
  title: 'Nothing to complement',
  description: 'The address names a configuration, a strategy or a cause that is not there any more, or that has no finished run.',
  suggestions: [{ label: 'Configurations', href: '/backtests', description: 'Every configuration with its runs' }, { label: 'Portfolios', href: PORTFOLIOS_PATH }],
}

/** How its later days stand beside the member that had done best alone. */
export const LATER_SAID: Record<'ahead' | 'behind' | 'even' | 'too_early', { label: string; tone: BadgeTone }> = {
  ahead: { label: 'Ahead of its best member', tone: 'success' },
  behind: { label: 'Behind its best member', tone: 'danger' },
  even: { label: 'No better, no worse', tone: 'neutral' },
  too_early: { label: 'Too early to tell', tone: 'neutral' },
}
