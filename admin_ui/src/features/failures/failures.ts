// What recurs in a strategy's sessions, in words (GET /api/market-days/causes, internal/admin/causes): each cause, how
// often it was noted out of how many sessions somebody looked at, whether it came back after a change, and what the page
// starts from it. A count never goes without what it is out of, and two causes are never added. Pure.

import type { BadgeTone, TimelineItem } from 'ioiti-ui'
import { formatDateTime, formatDay, formatPercent } from 'ioiti-ui'

import { claudeBy } from '@/features/agent/claudeWork'
import { anchorOf, shownValue } from '@/features/config/catalog'
import { sessionHref } from '@/features/marketDays/marketDays'
import { partnersPath } from '@/features/portfolios/portfolios'
import { changeSaid as ruleChangeSaid } from '@/features/ta/signals/rulePageModel'
import type { CausesParams } from '@/lib/api'
import { withFullStop } from '@/lib/sentence'
import type {
  CauseChange,
  CauseCount,
  CauseDay,
  CauseMeasured,
  CauseRow,
  CauseSession,
  CausesCoverage,
  CausesHead,
  CauseTest,
  DayCause,
  DayCauseWhole,
  DayNote,
  DayStrategy,
  JsonValue,
  OpenExperimentBody,
  QueueDraft,
  StrategyKind,
  TaRuleChange,
} from '@/lib/types'

// ── the causes ──

export const CAUSES: Record<DayCause, { label: string; said: string }> = {
  late_entry: { label: 'Late entry', said: 'The entry came after most of the swing.' },
  early_exit: { label: 'Early exit', said: 'The move went on after the position was sold.' },
  stop_tight: { label: 'Stop too tight', said: 'Stopped, then the price went the trade’s way.' },
  stop_wide: { label: 'Stop too wide', said: 'Losses ran to the stop without ever coming back.' },
  whipsaw: { label: 'Whipsaw', said: 'Longs and shorts lost in turn inside a range.' },
  against_trend: { label: 'Against the trend', said: 'Entries went against a straight session.' },
  gap: { label: 'Gap', said: 'The losses came as the opening gap filled or went on.' },
  release: { label: 'US release', said: 'The losses surrounded a scheduled release.' },
  no_signal: { label: 'No signal', said: 'The session moved and the script raised nothing.' },
  overtrading: { label: 'Too many trades', said: 'Many small trades, each paying the spread.' },
  spread: { label: 'Wide spread', said: 'Trades started far under zero for their spread.' },
  unpriced: { label: 'No quote', said: 'A signal or a position met a turbo without a quote.' },
  knock_out: { label: 'Knock-out', said: 'The index reached a turbo’s barrier.' },
  streak: { label: 'Losing streak', said: 'Several losses came in a row.' },
  deep_drawdown: { label: 'Deep drawdown', said: 'The day fell near its loss limit.' },
  one_trade: { label: 'One trade made the day', said: 'Without its best trade, the day lost.' },
  worked: { label: 'It worked', said: 'The session went as the strategy means it to.' },
  other: { label: 'Something else', said: 'Said in the note’s own words.' },
}

export const CAUSE_IDS = Object.keys(CAUSES) as DayCause[]
/** What names no failure: never called recurring. */
const NO_FAILURE: readonly DayCause[] = ['worked', 'other']
export const MOST_CAUSES = 5

/** Whether it names a failure: whether it comes back, or was corrected, is then worth saying. */
export function namesFailure(cause: DayCause): boolean {
  return !NO_FAILURE.includes(cause)
}

export function isCause(text: string | undefined): text is DayCause {
  return text !== undefined && Object.hasOwn(CAUSES, text)
}

/** What a page of this feature reads, kept from one to the next. */
export interface Asked {
  strategy: string | null
  period: string | null
}

function searchOf({ strategy, period }: Partial<Asked>, more: Record<string, string> = {}): string {
  const params = new URLSearchParams(more)
  if (strategy) params.set('strategy', strategy)
  if (period) params.set('period', period)
  const said = params.toString()
  return said ? `?${said}` : ''
}

export function failuresPath(asked: Partial<Asked> = {}): string {
  return `/recurring-failures${searchOf(asked)}`
}

export function causePath(cause: DayCause, asked: Partial<Asked> = {}, more: Record<string, string> = {}): string {
  return `/recurring-failures/${cause}${searchOf(asked, more)}`
}

// ── the strategies ──

export const KIND_LABELS: Record<StrategyKind, string> = {
  rule: 'Signal rule',
  configuration: 'Backtest configuration',
  script: 'Script, the newest run of any version',
}

const MODES = { live: 'live', shadow: 'in shadow', off: 'off' } as const

/** What it is, beside its name. */
export function strategySaid(of: Pick<DayStrategy, 'kind' | 'mode'>): string {
  return of.mode ? `${KIND_LABELS[of.kind]}, ${MODES[of.mode]}` : KIND_LABELS[of.kind]
}

export function strategyName(of: Pick<DayStrategy, 'name' | 'id'>): string {
  return of.name || of.id
}

/** The page of what a note, or an experiment, is about; null for what names none. */
export function strategyPath(strategy: string | null | undefined): string | null {
  const [kind, id] = (strategy ?? '').split(':')
  if (!id) return null
  if (kind === 'rule') return `/ta/signals/${id}`
  if (kind === 'configuration') return `/backtests/configurations/${id}`
  return kind === 'script' ? `/ta/indicators/${id}` : null
}

// ── the counts ──

const several = (count: number, one: string, many = `${one}s`) => `${count} ${count === 1 ? one : many}`

/** Two numbers, never one alone. */
export function counted({ with: some, of }: CauseCount): string {
  return `${some} of ${of}`
}

/** What the counts rest on, said before them. */
export function coverageSentence(coverage: CausesCoverage): string {
  if (coverage.sessions === 0) return 'No session of it has a result in these days.'
  const losing = coverage.losing === 0
    ? 'No session lost'
    : `${coverage.losing_noted} of the ${several(coverage.losing, 'losing session')} ${coverage.losing_noted === 1 ? 'has' : 'have'} a note`
  return coverage.winning === 0 ? `${losing}.` : `${losing}; ${coverage.winning_noted} of the ${coverage.winning} winning ones.`
}

/** What is left out of the counts, a sentence each. */
export function leftOutSentences(head: Pick<CausesHead, 'lockbox' | 'unread' | 'unnamed' | 'noted_without_result' | 'strategy'>): string[] {
  const said: string[] = []
  if (head.unread) said.push('Its real trades could not be read: these are its days on paper alone.')
  if (head.lockbox > 0) said.push(`${several(head.lockbox, 'session')} in the lock box ${head.lockbox === 1 ? 'is' : 'are'} left out: neither noted nor counted.`)
  if (head.unnamed.notes > 0) {
    said.push(`${several(head.unnamed.notes, 'note')} on ${several(head.unnamed.days.length, 'day')} ${head.unnamed.notes === 1 ? 'names' : 'name'} no strategy, so ${head.unnamed.notes === 1 ? 'it counts' : 'they count'} for none. Each is read on its day, in Market days.`)
  }
  if (head.noted_without_result.length > 0) {
    said.push(`${several(head.noted_without_result.length, 'day')} noted for it ${head.noted_without_result.length === 1 ? 'has' : 'have'} no result here, and ${head.noted_without_result.length === 1 ? 'is' : 'are'} not counted.`)
  }
  return said
}

/** The rows in three parts: noted at least once, only met by what measures them, and neither. */
export function partsOf(rows: readonly CauseRow[]): { noted: CauseRow[]; measured: CauseRow[]; neither: CauseRow[] } {
  const noted = rows.filter((row) => row.sessions > 0)
  const others = rows.filter((row) => row.sessions === 0)
  const met = (row: CauseRow) => (row.measured?.with ?? 0) > 0 && namesFailure(row.cause)
  return { noted, measured: others.filter(met), neither: others.filter((row) => !met(row)) }
}

/** Whether a cause recurs, by the one rule, and why. */
export function recurringSaid(row: CauseRow, means: CausesHead['means']): { label: string; tone: BadgeTone; why: string } {
  const rule = `Recurring is ${means.recurring.sessions} sessions or more, in ${means.recurring.weeks} different weeks or more.`
  const seen = `Noted on ${several(row.sessions, 'session')} in ${several(row.weeks, 'week')}.`
  if (!namesFailure(row.cause)) {
    return { label: row.cause === 'worked' ? 'No failure' : 'Not one cause', tone: 'neutral', why: 'It names no failure to correct: it is counted, and never called recurring.' }
  }
  if (row.recurring) return { label: 'Recurring', tone: 'warning', why: `${seen} ${rule}` }
  return { label: 'Not recurring', tone: 'neutral', why: `${seen} ${rule}` }
}

const SINCE: Record<CauseChange['verdict'], { label: string; tone: BadgeTone }> = {
  too_early: { label: 'Too early to say', tone: 'neutral' },
  not_seen_since: { label: 'Not seen to recur since', tone: 'success' },
  still_there: { label: 'Still there', tone: 'danger' },
}

export function sinceSaid(change: Pick<CauseChange, 'verdict'>): { label: string; tone: BadgeTone } {
  return SINCE[change.verdict]
}

/** A cause on both sides of a change, as plain counts. */
export function sinceSentence(change: Pick<CauseChange, 'before' | 'after' | 'older'>): string {
  const sides = `Noted on ${counted(change.before)} sessions before, on ${counted(change.after)} since.`
  return change.older ? `${sides} ${change.older} session${change.older === 1 ? '' : 's'} since ran an earlier version and ${change.older === 1 ? 'says' : 'say'} nothing of this one.` : sides
}

/** What changed, in a few words. */
export function changeTitle(change: Pick<CauseChange, 'kind' | 'version'>): string {
  switch (change.kind) {
    case 'rule':
      return 'What the rule runs changed'
    case 'settings':
      return 'Trading settings saved'
    case 'version':
      return `Version ${change.version} of the script saved`
    case 'live':
      return 'The rule was taken live'
    case 'left_live':
      return 'The rule left live'
  }
}

const RULE_PARTS: readonly string[] = ['script', 'libraries', 'asset', 'side', 'bars', 'history_days', 'input']

/** What changed, a line each. */
export function changeDetails(change: Pick<CauseChange, 'kind' | 'changes'>): string[] {
  return (change.changes ?? []).map((one) => {
    if (change.kind === 'settings') {
      return `${one.what}: ${shownValue(one.before as JsonValue)} → ${shownValue(one.after as JsonValue)}`
    }
    if (one.what === 'alerts') return 'What its alerts do.'
    return RULE_PARTS.includes(one.what) ? ruleChangeSaid(one as unknown as TaRuleChange) : one.what
  })
}

/** What the sessions themselves say of a cause, noted or not. */
export function measuredSentence(measured: CauseMeasured | null): string {
  if (!measured) return 'Nothing measures it: it is a judgement, which a note alone says.'
  const parts = [`${measured.said}: ${counted(measured)} sessions, ${measured.both} of them noted for it too.`]
  if (measured.unknown > 0) parts.push(`${several(measured.unknown, 'session')} ${measured.unknown === 1 ? 'does' : 'do'} not say.`)
  if (measured.sold_before) parts.push(`On ${several(measured.sold_before, 'session')}, a position was sold ahead of a release.`)
  return parts.join(' ')
}

// ── a session ──

const SOURCES = { real: 'Real trades', paper: 'On paper', run: 'Its run' } as const

/** Where a session's result was read, and the page of that day. */
export function sourceOf(session: Pick<CauseSession, 'source' | 'run' | 'run_day' | 'day' | 'version'>, strategy: DayStrategy | null): { label: string; href: string | null } {
  const label = session.source === 'run' && strategy?.kind === 'script' && session.version ? `Its run, version ${session.version}` : SOURCES[session.source]
  if (session.source !== 'run' && strategy?.kind === 'rule') return { label, href: `/ta/signals/${strategy.id}/live/${session.day}` }
  return { label, href: session.run && session.run_day ? `/backtests/${session.run}/days/${session.day}` : null }
}

export type DayMark = 'noted' | 'measured' | 'looked' | 'none'

/** What a day of the calendar shows of the cause: noted for it, only measured, noted for something else, never looked at. */
export function dayMark(day: Pick<CauseDay, 'noted' | 'measured' | 'looked'>): DayMark {
  if (day.noted) return 'noted'
  if (day.measured) return 'measured'
  return day.looked ? 'looked' : 'none'
}

export const MARKS: Record<DayMark, string> = {
  noted: 'Noted for it',
  measured: 'Meets what measures it, not noted for it',
  looked: 'Noted, for something else',
  none: 'Nobody noted it',
}

export function dayMarkSaid(day: CauseDay): string {
  const result = day.trades === 0 ? 'no trade' : `${formatPercent(day.percent, true)} in ${several(day.trades, 'trade')}`
  return `${formatDay(day.day)}: ${result}. ${MARKS[dayMark(day)]}`
}

// ── a note ──

/** Who wrote a note, and the conversation it was written in. */
export function noteBy(note: Pick<DayNote, 'by'>): { label: string; href: string | null } {
  if (note.by === 'operator') return { label: 'You', href: null }
  if (note.by.startsWith('agent:')) return { label: 'The AI agent', href: `/agent/${encodeURIComponent(note.by.slice('agent:'.length))}` }
  return { label: claudeBy(note.by) ?? note.by, href: null }
}

/** The notes of a day that a later one stands for: read, and no longer counted. */
export function answeredNotes(notes: readonly Pick<DayNote, 'answers'>[]): Set<string> {
  return new Set(notes.flatMap((note) => (note.answers ? [note.answers] : [])))
}

/** What the calendar of Market days says of a session's notes. */
export function notedLine(noted: { notes: number; causes: DayCause[] } | undefined): string | null {
  if (!noted) return null
  return `${several(noted.notes, 'note')}: ${noted.causes.map((cause) => CAUSES[cause]?.label ?? cause).join(', ')}`
}

// ── from a cause ──

/** The most days an experiment takes its idea from (the journal's own limit). */
export const MOST_DAYS = 20

/** The newest noted days, which an idea on the cause comes from, and how many there is no room for. */
export function motivatingDays(sessions: readonly Pick<CauseSession, 'day' | 'noted'>[]): { days: string[]; leftOut: number } {
  const noted = sessions.filter((session) => session.noted).map((session) => session.day).sort()
  const days = noted.slice(-MOST_DAYS)
  return { days, leftOut: noted.length - days.length }
}

export function leftOutSaid(leftOut: number): string | null {
  if (leftOut === 0) return null
  return `The ${MOST_DAYS} newest of the ${MOST_DAYS + leftOut} noted sessions: an experiment takes ${MOST_DAYS} days at most, and the ${leftOut} oldest are left out.`
}

/** What the notes say of the cause, in one sentence: where an idea on it comes from. */
export function groundSentence(found: Pick<DayCauseWhole, 'cause' | 'row' | 'strategy'>): string {
  const { row, strategy } = found
  const made = row.percent === null ? '' : ` Those sessions made ${formatPercent(row.percent, true)} together.`
  return `“${CAUSES[found.cause].label}” was noted on ${row.sessions} of the ${several(row.noted, 'session')} noted for ${strategy ? strategyName(strategy) : 'the strategy'}, in ${several(row.weeks, 'week')}.${made}`
}

/** An experiment on the cause, to be filled in: its hypothesis and its family are the operator's to say. */
export function experimentDraft(found: DayCauseWhole): OpenExperimentBody {
  return {
    title: '',
    hypothesis: '',
    family: '',
    plan: '',
    motivated_by: motivatingDays(found.sessions).days,
    cause: found.cause,
    about: found.strategy?.strategy,
  }
}

export function experimentProblem(draft: Pick<OpenExperimentBody, 'title' | 'hypothesis' | 'family'>): string | null {
  if (!draft.title.trim()) return 'Give it a title'
  if (!draft.hypothesis.trim()) return 'Say what the data could refute'
  if (!draft.family.trim()) return 'Name its family of ideas'
  return null
}

/** The same idea, left to the research autopilot. */
export function queueDraft(found: DayCauseWhole): QueueDraft {
  return { title: '', hypothesis: '', family: '', rationale: groundSentence(found), motivated_by: motivatingDays(found.sessions).days }
}

/** The tests that are a setting of a backtest, or a thing a backtest has: tried on the strategy's own run. */
const ON_A_RUN: readonly CauseTest['id'][] = ['exit_sweep', 'hours', 'releases', 'max_spread', 'turbo_price']

/** Where a test starts, or why it cannot yet. */
export function testStart(test: CauseTest, found: Pick<DayCauseWhole, 'base' | 'strategy' | 'cause'>): { href: string; label: string } | { why: string } {
  if (test.id === 'availability') return { href: '/data/providers/saxo', label: 'Turbos without a quote' }
  if (test.id === 'script') {
    const path = strategyPath(found.strategy?.strategy)
    return path ? { href: path, label: found.strategy?.kind === 'rule' ? 'The rule, day by day' : 'Open it' } : { why: 'No strategy to open.' }
  }
  if (!found.base) {
    return { why: found.strategy?.kind === 'rule' ? 'Link a backtest configuration to the rule, on its page, to start from its run.' : 'It has no run to start from.' }
  }
  if (test.id === 'bar_sizes') return { href: `/backtests/${found.base}/sizes`, label: 'Its run on other bar sizes' }
  if (test.id === 'two_parts' || test.id === 'limit') return { href: `/backtests/${found.base}#twins`, label: 'Its run with and without' }
  if (test.id === 'partner' && found.strategy) {
    return { href: partnersPath({ about: found.strategy.strategy, cause: found.cause }), label: 'Strategies that won them' }
  }
  if (test.id === 'caps_off') return { href: `/backtests/${found.base}#caps`, label: 'The day’s caps of its run' }
  return ON_A_RUN.includes(test.id) ? { href: `/backtests/new?again=${found.base}`, label: 'Run it again with changes' } : { why: 'It has no page to start from.' }
}

/** Where a setting that answers a cause is set, once a backtest says it helps. */
export function settingPath(test: CauseTest['id']): string | null {
  switch (test) {
    case 'hours':
      return '/config/hours#b-day'
    case 'releases':
      return '/config/hours#b-news'
    case 'max_spread':
      return `/config/sizing#${anchorOf('trade.config.turbo_preference.max_spread_percent')}`
    case 'turbo_price':
      return `/config/sizing#${anchorOf('trade.config.turbo_preference.price_range.min')}`
    default:
      return null
  }
}

// ── what both pages ask ──

/** What the server is asked, from what the address keeps. */
export function askedOf(strategy: string, period: { from?: string | null; to?: string | null }): CausesParams {
  return { strategy: strategy || null, from: period.from, to: period.to }
}

/** The page of a session, in Market days. */
export const dayPath = (day: string): string => sessionHref(day)

// ── the calendar ──

export interface CalendarWeek {
  /** Its Monday. */
  week: string
  /** Monday to Friday; null where the strategy has no result. */
  days: (CauseDay | null)[]
}

const DAY_MS = 86_400_000

/** The sessions as weeks, the newest first: a week without a result is left out. */
export function weeksOf(calendar: readonly CauseDay[]): CalendarWeek[] {
  const weeks = new Map<string, (CauseDay | null)[]>()
  for (const day of calendar) {
    const at = new Date(`${day.day}T12:00:00Z`)
    const place = (at.getUTCDay() + 6) % 7
    if (Number.isNaN(place) || place > 4) continue
    const monday = new Date(at.getTime() - place * DAY_MS).toISOString().slice(0, 10)
    const days = weeks.get(monday) ?? [null, null, null, null, null]
    days[place] = day
    weeks.set(monday, days)
  }
  return [...weeks].map(([week, days]) => ({ week, days })).sort((one, other) => (one.week < other.week ? 1 : -1))
}

// ── what changed ──

/** The changes as the timeline shows them, in the order they were made; whether each corrected the cause, where it is a failure. */
export function changeItems(changes: readonly CauseChange[], timeZone: string, cause: DayCause): TimelineItem[] {
  return changes.map((change, index) => {
    const details = changeDetails(change).map(withFullStop)
    const judged = change.correction && namesFailure(cause)
    const verdict = judged ? ` ${sinceSaid(change).label}.` : change.correction ? '' : ' It changed nothing the strategy runs: it corrects nothing.'
    return {
      id: `${change.kind}-${index}`,
      title: changeTitle(change),
      timestamp: formatDateTime(change.at, timeZone),
      status: judged && change.verdict === 'still_there' ? 'warning' : change.verdict === 'too_early' ? 'pending' : 'completed',
      description: `${[...details, sinceSentence(change)].join(' ')}${verdict}`,
    }
  })
}

export const CAUSE_NOT_FOUND = {
  title: 'No such cause',
  description: 'The address names a cause WATA does not count, or a strategy that is not there any more.',
  suggestions: [{ label: 'Recurring failures', href: '/recurring-failures' }],
}
