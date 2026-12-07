// What the Market days page says of a session and of the configurations set against the kinds of day: its words,
// the month it draws, the figures of a window, why a session has its type, and how much a cell of the matrix can be
// believed. Nothing here draws: every sentence of the page is written here once, and tested.

import type {
  DayGap,
  DayShape,
  DaySize,
  MarketDayCell,
  MarketDayConfiguration,
  MarketDayContext,
  MarketDayFeatures,
  MarketDayMatrix,
  MarketDaySession,
  MarketDayStatus,
  MarketDayType,
  MarketDayView,
  MarketDayWindow,
} from '@/lib/types'

export const SHAPES: readonly DayShape[] = ['trend_up', 'trend_down', 'reversal', 'range', 'mixed']
export const SIZES: readonly DaySize[] = ['quiet', 'normal', 'expansion']

export const SHAPE_LABELS: Record<DayShape, string> = {
  trend_up: 'Trend up',
  trend_down: 'Trend down',
  reversal: 'Reversal',
  range: 'Range',
  mixed: 'Mixed',
}

/** A shape in one sign, beside its word and its colour: a colour is never alone. */
export const SHAPE_GLYPHS: Record<DayShape, string> = {
  trend_up: '↗',
  trend_down: '↘',
  reversal: '↺',
  range: '↔',
  mixed: '≈',
}

export const SHAPE_NOTES: Record<DayShape, string> = {
  trend_up: 'Went up nearly straight, and closed near its high',
  trend_down: 'Went down nearly straight, and closed near its low',
  reversal: 'An early extreme away from the open, then a close across the range that took most of it back',
  range: 'Went nowhere: a small move from open to close, with several turns',
  mixed: 'None of the others: no rule held',
}

export const SIZE_LABELS: Record<DaySize, string> = { quiet: 'Quiet', normal: 'Normal', expansion: 'Expansion' }

export const SIZE_NOTES: Record<DaySize, string> = {
  quiet: 'A range well under the median of the ten sessions before',
  normal: 'A range near the median of the ten sessions before',
  expansion: 'A range well over the median of the ten sessions before',
}

export const GAP_LABELS: Record<DayGap, string> = { gap_down: 'Gap down', flat: 'Flat open', gap_up: 'Gap up' }

const COLUMN_LABELS: Record<string, string> = {
  ...SHAPE_LABELS,
  ...SIZE_LABELS,
  ...GAP_LABELS,
  after_quiet: 'After a quiet session',
  after_normal: 'After a normal session',
  after_expansion: 'After an expansion',
}

/** A column of the matrix, in words. */
export function columnLabel(column: string): string {
  return COLUMN_LABELS[column] ?? column
}

export const VIEW_LABELS: Record<MarketDayView, string> = {
  shape: 'Shape',
  size: 'Size',
  gap: 'Opening gap',
  before: 'Session before',
}

/** What a view can be used for: a shape and a size are known at the close, a gap and the session before at the open. */
export const VIEW_NOTES: Record<MarketDayView, string> = {
  shape: 'A shape is known once the session is over: it says where a configuration earned, not when to run it.',
  size: 'A size is known once the session is over: it says where a configuration earned, not when to run it.',
  gap: 'The gap is known at the open: a difference here could be acted on, once later sessions confirm it.',
  before: 'The session before is known before the open: a difference here could be acted on, once later sessions confirm it.',
}

/** A reversal says which way it ended; the trends say it in their name. */
export function shapeLabel(shape: DayShape, direction: 'up' | 'down' | null | undefined): string {
  return shape === 'reversal' && direction ? `Reversal ${direction}` : SHAPE_LABELS[shape]
}

/** A session's type in words: its shape, then its size ("Trend up · Expansion"). */
export function typeLabel(kind: { shape: DayShape | null; direction?: 'up' | 'down' | null; size: DaySize | null }): string | null {
  if (!kind.shape) return null
  const shape = shapeLabel(kind.shape, kind.direction)
  return kind.size ? `${shape} · ${SIZE_LABELS[kind.size]}` : shape
}

/** Why a session has no type, in a few words. */
export const STATUS_LABELS: Record<MarketDayStatus, string> = {
  typed: 'Typed',
  in_progress: 'In progress',
  no_bars: 'No bars',
  thin: 'Too few bars',
  no_context: 'Too few sessions before',
  closed: 'US market closed',
}

export const STATUS_NOTES: Record<MarketDayStatus, string> = {
  typed: '',
  in_progress: 'The window is not over: its figures are those of the minutes so far, and it has no type yet.',
  no_bars: 'No bar of the index was kept for this window.',
  thin: 'Too many of its minutes have no bar, or a hole is too long: it is given no type, and counts in no median.',
  no_context: 'Fewer than five complete sessions before it: its range has nothing to be set against yet.',
  closed: 'The US market was closed: the index still quotes, but the session is given no type and counts nowhere.',
}

// ── the month ──

export interface DayCell {
  day: string
  date: number
  weekend: boolean
  today: boolean
  /** The session of that day, when the answer holds one. */
  session: MarketDaySession | null
}

export interface MonthView {
  month: string
  label: string
  /** Weeks from Monday; null before the month's first day and after its last. */
  weeks: (DayCell | null)[][]
}

const MONTH = /^\d{4}-(0[1-9]|1[0-2])$/

export function isMonth(text: string | null | undefined): text is string {
  return typeof text === 'string' && MONTH.test(text)
}

export function monthOf(day: string): string {
  return day.slice(0, 7)
}

export function shiftMonth(month: string, by: number): string {
  const [year, number] = month.split('-').map(Number)
  const moved = new Date(Date.UTC(year, number - 1 + by, 1))
  return moved.toISOString().slice(0, 7)
}

const WEEKDAY = new Intl.DateTimeFormat('en-GB', { weekday: 'long', timeZone: 'UTC' })
const MONTH_NAME = new Intl.DateTimeFormat('en-GB', { month: 'long', timeZone: 'UTC' })

export function monthLabel(month: string): string {
  const [year, number] = month.split('-').map(Number)
  return `${MONTH_NAME.format(new Date(Date.UTC(year, number - 1, 1)))} ${year}`
}

/**
 * A day in words: "Thursday 5 November 2026". Put together part by part: a browser's own long date has a comma
 * after the weekday in some versions and none in others.
 */
export function dayLabel(day: string, weekday = true): string {
  const date = new Date(`${day}T12:00:00Z`)
  if (Number.isNaN(date.getTime())) return day
  const said = `${date.getUTCDate()} ${MONTH_NAME.format(date)} ${date.getUTCFullYear()}`
  return weekday ? `${WEEKDAY.format(date)} ${said}` : said
}

/** The month as weeks from Monday, each day with its session when there is one. */
export function monthGrid(month: string, sessions: readonly MarketDaySession[], today: string): MonthView {
  const [year, number] = month.split('-').map(Number)
  const byDay = new Map(sessions.map((session) => [session.day, session]))
  const days = new Date(Date.UTC(year, number, 0)).getUTCDate()
  // Monday first: Sunday (0) is the seventh.
  const lead = (new Date(Date.UTC(year, number - 1, 1)).getUTCDay() + 6) % 7
  const cells: (DayCell | null)[] = Array.from({ length: lead }, () => null)
  for (let date = 1; date <= days; date += 1) {
    const day = `${month}-${String(date).padStart(2, '0')}`
    const place = (lead + date - 1) % 7
    cells.push({ day, date, weekend: place >= 5, today: day === today, session: byDay.get(day) ?? null })
  }
  while (cells.length % 7 !== 0) cells.push(null)
  const weeks: (DayCell | null)[][] = []
  for (let start = 0; start < cells.length; start += 7) weeks.push(cells.slice(start, start + 7))
  return { month, label: monthLabel(month), weeks }
}

/** The months the calendar can go to: from the first session kept to the last. */
export function monthBounds(first: string | null, last: string | null, today: string): { first: string; last: string } {
  const end = monthOf(last && last > today ? last : today)
  return { first: first ? monthOf(first) : end, last: end }
}

// ── the configurations ──

const LETTERS = 'ABCDEFGHIJKL'

const RULE_LETTERS = { real: 'R', paper: 'P' } as const

/**
 * A letter for each picked configuration, in the order they are picked: a cell has no room for a name. A live rule's
 * own rows are R (its real trades) and P (its days on paper), numbered from the second rule on.
 */
export function lettersOf(picked: readonly string[], rules: readonly MarketDayConfiguration[] = []): Record<string, string> {
  const letters: Record<string, string> = Object.fromEntries(picked.map((id, index) => [id, LETTERS[index] ?? '?']))
  const seen: string[] = []
  for (const row of rules) {
    if (!row.kind || !row.rule) continue
    if (!seen.includes(row.rule)) seen.push(row.rule)
    const place = seen.indexOf(row.rule)
    letters[row.id] = `${RULE_LETTERS[row.kind]}${place === 0 ? '' : place + 1}`
  }
  return letters
}

/** Where a row of the table leads: a backtest configuration's page, or the rule's for its own rows. */
export function rowHref(row: { id: string; kind?: 'real' | 'paper'; rule?: string }): string {
  return row.kind && row.rule ? `/ta/signals/${row.rule}` : `/backtests/configurations/${row.id}`
}

/**
 * Where a result of a session leads: the run's day that tested it, or, for a live rule's own rows, the day of its real
 * trades beside its paper day and its backtest. Null when there is nowhere.
 */
export function resultHref(entry: { run: string | null; run_day: string | null; kind?: 'real' | 'paper'; rule?: string }): string | null {
  if (!entry.run_day) return null
  if (entry.kind && entry.rule) return `/ta/signals/${entry.rule}/live/${entry.run_day}`
  return entry.run ? `/backtests/${entry.run}/days/${entry.run_day}` : null
}

export function configurationName(configurations: readonly MarketDayConfiguration[], id: string): string {
  return configurations.find((configuration) => configuration.id === id)?.name ?? id
}

/** What a cell of the calendar says of the day's best configuration: its letter, or "=" when two stand within a hair. */
export function bestMark(
  session: MarketDaySession,
  letters: Record<string, string>,
  configurations: readonly MarketDayConfiguration[],
): { text: string; label: string } | null {
  if (!session.best) return null
  if (session.best.tied || !session.best.configuration) {
    return { text: '=', label: 'The best results of the day are within 0.05 point of each other: no best' }
  }
  const id = session.best.configuration
  return { text: letters[id] ?? '?', label: `Best of the day: ${configurationName(configurations, id)}` }
}

// ── figures ──

const MINUS = '−'

function fixed(value: number, digits: number): string {
  // "-0.00" is nought.
  const text = Math.abs(value).toFixed(digits)
  return Number(text) === 0 ? text : `${value < 0 ? MINUS : ''}${text}`
}

/** A signed result in points: "+1.24 %", "−0.80 %", "0.00 %"; a dash when there is none. */
export function signedPercent(value: number | null | undefined, digits = 2): string {
  if (value === null || value === undefined || !Number.isFinite(value)) return '—'
  const text = fixed(value, digits)
  return `${value > 0 && Number(text) !== 0 ? '+' : ''}${text} %`
}

/** A size in percent, without a sign: a range, a volatility. */
export function plainPercent(value: number | null | undefined, digits = 2): string {
  if (value === null || value === undefined || !Number.isFinite(value)) return '—'
  return `${fixed(value, digits)} %`
}

/** A share of one as a percentage: 0.82 is "82 %". */
export function sharePercent(value: number | null | undefined): string {
  if (value === null || value === undefined || !Number.isFinite(value)) return '—'
  return `${Math.round(value * 100)} %`
}

/** A ratio: 1.42 is "×1.42". */
export function timesOver(value: number | null | undefined): string {
  if (value === null || value === undefined || !Number.isFinite(value)) return '—'
  return `×${fixed(value, 2)}`
}

function plain(value: number | null | undefined): string {
  if (value === null || value === undefined || !Number.isFinite(value)) return '—'
  return Number.isInteger(value) ? String(value) : fixed(value, 2)
}

/** The city a timezone is named after: "America/New_York" is "New York". */
export function cityOf(timeZone: string): string {
  return (timeZone.split('/').pop() ?? timeZone).replaceAll('_', ' ')
}

const clocks = new Map<string, Intl.DateTimeFormat>()

/** A moment as a clock time of a timezone: "09:42". */
export function clockIn(moment: number | string | null | undefined, timeZone: string): string | null {
  if (moment === null || moment === undefined) return null
  const date = new Date(typeof moment === 'number' ? moment * 1000 : moment)
  if (Number.isNaN(date.getTime())) return null
  let clock = clocks.get(timeZone)
  if (!clock) {
    clock = new Intl.DateTimeFormat('en-GB', { timeZone, hourCycle: 'h23', hour: '2-digit', minute: '2-digit' })
    clocks.set(timeZone, clock)
  }
  return clock.format(date)
}

/** The moment so many minutes into a window, in seconds. */
export function minuteMoment(start: string, minute: number | null | undefined): number | null {
  const began = Date.parse(start)
  if (minute === null || minute === undefined || Number.isNaN(began)) return null
  return began / 1000 + minute * 60
}

/** A window's hours as it is written: "02:00 to 16:00 New York", its end another city's when it is. */
export function windowHours(window: MarketDayWindow): string {
  const city = cityOf(window.timezone)
  const other = window.end_timezone && window.end_timezone !== window.timezone ? cityOf(window.end_timezone) : null
  return other ? `${window.start} ${city} to ${window.end} ${other}` : `${window.start} to ${window.end} ${city}`
}

export interface Figure {
  label: string
  value: string
  hint?: string
}

/** A time of the market, with the trading timezone's in its hint when it is another. */
function marketTime(moment: number | null, marketZone: string, tradingZone: string): { value: string; hint?: string } {
  const market = clockIn(moment, marketZone)
  if (!market) return { value: '—' }
  const trading = marketZone === tradingZone ? null : clockIn(moment, tradingZone)
  return { value: `${market} ${cityOf(marketZone)}`, hint: trading ? `${trading} in ${cityOf(tradingZone)}` : undefined }
}

/** The four figures a session is read by first. */
export function keyFigures(features: MarketDayFeatures, context: MarketDayContext | null): Figure[] {
  const relative = context?.relative_range
  return [
    {
      label: 'Range',
      value: plainPercent(features.range_percent),
      hint:
        relative !== null && relative !== undefined
          ? `${timesOver(relative)} the median of the sessions before (${plainPercent(context?.median_range_percent)})`
          : 'High to low, as a share of the open',
    },
    {
      label: 'How straight',
      value: plain(features.efficiency_walk),
      hint: `1 is a random walk. Efficiency ${plain(features.efficiency)} over ${features.steps ?? 0} five-minute steps`,
    },
    {
      label: 'Closed at',
      value: sharePercent(features.close_location),
      hint: `of its range, from its low. Open to close: ${signedPercent(features.change_percent)}`,
    },
    {
      label: 'Turns',
      value: plain(context?.reversals),
      hint:
        context?.reversal_size_percent !== null && context?.reversal_size_percent !== undefined
          ? `Moves of ${plainPercent(context.reversal_size_percent)} or more against the one before`
          : 'Counted once five sessions before give a size to count them at',
    },
  ]
}

/** Every other figure of a window, for the part of the panel that opens on demand. */
export function otherFigures(
  features: MarketDayFeatures,
  context: MarketDayContext | null,
  marketZone: string,
  tradingZone: string,
  previous: { session: string } | null,
): Figure[] {
  const high = marketTime(minuteMoment(features.start, features.high_minute), marketZone, tradingZone)
  const low = marketTime(minuteMoment(features.start, features.low_minute), marketZone, tradingZone)
  const filled = marketTime(minuteMoment(features.start, features.gap_touched_minute), marketZone, tradingZone)
  const noGap = features.gap_percent === null || features.gap_percent === undefined
  const figures: Figure[] = [
    {
      label: 'Opening gap',
      value: noGap ? '—' : `${signedPercent(features.gap_percent)}${context?.gap ? ` (${GAP_LABELS[context.gap].toLowerCase()})` : ''}`,
      hint: noGap
        ? 'No close of a session before was found within seven days'
        : `Against the close of 16:00 New York${previous ? ` of ${dayLabel(previous.session, false)}` : ''}`,
    },
    {
      label: 'Gap closed',
      value: noGap ? '—' : features.gap_touched_minute === null || features.gap_touched_minute === undefined ? 'Not in this window' : `At ${filled.value}`,
      hint: noGap ? undefined : filled.hint ?? 'The first minute whose bar held the close before',
    },
    { label: 'Open to close', value: signedPercent(features.change_percent), hint: `${sharePercent(features.body_share)} of the range` },
    { label: 'Realised volatility', value: plainPercent(features.volatility_percent), hint: 'The root of the summed squares of the five-minute returns' },
    {
      label: 'First hour',
      value: features.first_hour ? plainPercent(features.first_hour.range_percent) : '—',
      hint: features.first_hour
        ? `${sharePercent(features.first_hour.share)} of the window's range; open to its end ${signedPercent(features.first_hour.change_percent)}`
        : 'The window is shorter than an hour',
    },
    { label: 'High at', value: high.value, hint: high.hint },
    { label: 'Low at', value: low.value, hint: low.hint },
    {
      label: 'Average price',
      value: plain(features.average_price),
      hint: features.average_weighted
        ? 'Weighted by the quote changes of each minute: the feed has no traded volume, so this is not a true VWAP'
        : 'A plain average of the minutes: the feed gave no quote count',
    },
    {
      label: 'Crossed its average',
      value: features.average_crosses === null || features.average_crosses === undefined ? '—' : `${features.average_crosses} times`,
      hint: `Above it ${sharePercent(features.above_average_share)} of the time`,
    },
    {
      label: 'Relative activity',
      value: timesOver(context?.relative_activity),
      hint:
        context?.relative_activity !== null && context?.relative_activity !== undefined
          ? 'Quote changes a minute against the median of the twenty sessions before: what stands for relative volume'
          : 'Needs twenty sessions of this feed before it: what stands for relative volume',
    },
    {
      label: 'Bars',
      value: `${features.bars} of ${features.minutes} min`,
      hint: `${sharePercent(features.coverage)} of its minutes; longest hole ${features.longest_hole ?? 0} min`,
    },
  ]
  return figures
}

// ── why a session has its type ──

const CHECK_LABELS: Record<string, string> = {
  first_move_share: 'First move away from the open, as a share of the range',
  extreme_at: 'That extreme came, as a share of the window',
  close_across: 'Closed across the range from that extreme',
  taken_back: 'Share of the first move taken back',
  major_turns: 'Turns of half its own range',
  efficiency_walk: 'How straight it went (1 is a random walk)',
  body_share: 'Open to close, as a share of the range',
  close_toward: 'Closed toward its direction, as a share of the range',
  change_percent: 'Open to close in its direction, in %',
  reversals: 'Turns counted',
}

export interface WhyCheck {
  id: string
  label: string
  state: 'pass' | 'fail' | 'open'
  detail: string
}

export interface Why {
  id: string
  title: string
  held: boolean
  checks: WhyCheck[]
}

/**
 * Why a session has its shape: the rule that named it with the figures it compared, or, for a mixed one, every rule
 * with what kept it from holding.
 */
export function whyOf(kind: MarketDayType): Why[] {
  const described = kind.rules.map((rule, index) => {
    const held = rule.checks.every((check) => check.met)
    return {
      id: `${rule.shape}-${rule.direction ?? 'none'}-${index}`,
      title: shapeLabel(rule.shape, rule.direction),
      held,
      checks: rule.checks.map((check): WhyCheck => ({
        id: `${index}-${check.name}`,
        label: CHECK_LABELS[check.name] ?? check.name,
        state: check.value === null || check.value === undefined ? 'open' : check.met ? 'pass' : 'fail',
        detail:
          check.value === null || check.value === undefined
            ? `Not known; ${check.bound === 'at_least' ? 'at least' : 'at most'} ${plain(check.limit)} wanted.`
            : `${plain(check.value)}, ${check.bound === 'at_least' ? 'at least' : 'at most'} ${plain(check.limit)} wanted.`,
      })),
    }
  })
  const decided = described.find((rule) => rule.held)
  return decided ? [decided] : described
}

// ── the matrix ──

/** What a cell that stands apart is called, in the word a screen reader hears with its figure. */
export const APART = 'Stands apart'

/**
 * What stands under a cell's mean, always: how many sessions it holds, and how many of them won; under the fewest a
 * cell is judged from, that they are too few, in place of a count nothing can be read from.
 */
export function cellLine(cell: { n: number; up: number; few: boolean }): string {
  if (cell.n === 0) return 'n 0'
  return cell.few ? `n ${cell.n} · too few` : `${cell.up}/${cell.n} up · n ${cell.n}`
}

/** A cell in a sentence, for a screen reader and the cell's hint. */
export function cellSentence(cell: MarketDayCell, configuration: string, minimum: number): string {
  const column = columnLabel(cell.column)
  if (cell.n === 0) return `${configuration}, ${column}: no session.`
  const base = `${configuration}, ${column}: ${signedPercent(cell.mean)} a session on average over ${cell.n} session${cell.n === 1 ? '' : 's'}, ${cell.up} up and ${cell.down} down, median ${signedPercent(cell.median)}.`
  if (cell.few) return `${base} Fewer than ${minimum} sessions: too few to tell anything.`
  if (cell.marked) return `${base} Apart from its other sessions once every tested cell is taken together.`
  if (cell.p !== null && cell.p !== undefined) return `${base} Shuffled sessions are this far apart ${Math.round(cell.p * 100)} % of the time.`
  return base
}

/** What the matrix can and cannot tell, in one sentence under it. */
export function matrixSentence(matrix: MarketDayMatrix): string {
  const shuffles = `${matrix.permutations.toLocaleString('en-GB')} shuffles of the sessions`
  if (matrix.rows.length === 0) return 'No configuration is picked.'
  if (matrix.tested === 0) {
    return `No cell holds ${matrix.minimum} sessions or more with other sessions to be set against: nothing can be told from chance yet.`
  }
  const cells = `${matrix.tested} cell${matrix.tested === 1 ? '' : 's'}`
  if (matrix.marked === 0) {
    return `${cells} tested together against ${shuffles}: none stands apart from what chance gives.`
  }
  return `${cells} tested together against ${shuffles}: ${matrix.marked} stand${matrix.marked === 1 ? 's' : ''} apart, false finds held to ${Math.round(matrix.q * 100)} %. A lead to check on later sessions, not a rule.`
}

/** The cell the page marks, as the address keeps it. */
export function markKey(configuration: string, column: string): string {
  return `${configuration}:${column}`
}

/** The sessions of the cell the address marks; null when it names no cell of this matrix. */
export function markedDays(matrix: MarketDayMatrix, mark: string | null): { configuration: string; column: string; days: Set<string> } | null {
  if (!mark) return null
  const [configuration, column] = mark.split(':')
  const cell = matrix.rows.find((row) => row.configuration === configuration)?.cells.find((each) => each.column === column)
  return cell ? { configuration, column, days: new Set(cell.days) } : null
}

/** A configuration's result of a day in a line: "+1.24 % in 2 trades, 1 won". */
export function resultLine(result: { percent: number; trades: number; wins: number }): string {
  if (result.trades === 0) return 'No trade'
  return `${signedPercent(result.percent)} in ${result.trades} trade${result.trades === 1 ? '' : 's'}, ${result.wins} won`
}

/** What a cell of the calendar says in its hint, line by line. */
export function sessionLines(
  session: MarketDaySession,
  letters: Record<string, string>,
  configurations: readonly MarketDayConfiguration[],
): string[] {
  const lines: string[] = []
  const kind = typeLabel(session)
  if (session.status === 'typed' && kind) lines.push(kind)
  else lines.push(session.status === 'closed' && session.us_name ? `US market closed: ${session.us_name}` : STATUS_LABELS[session.status])
  if (session.us === 'early_close') lines.push(`Early close${session.us_name ? `: ${session.us_name}` : ''}`)
  if (session.range_percent !== null) {
    lines.push(`Range ${plainPercent(session.range_percent)}${session.relative_range !== null ? ` (${timesOver(session.relative_range)} the usual)` : ''}`)
  }
  if (session.releases.length > 0) lines.push(`US release${session.releases.length === 1 ? '' : 's'}: ${session.releases.join(', ')}`)
  if (session.lockbox) lines.push('In the lock box: results are not shown')
  for (const [id, result] of Object.entries(session.results)) {
    lines.push(`${letters[id] ?? '?'} ${configurationName(configurations, id)}: ${resultLine(result)}${result.partial ? ' (recorded in part)' : ''}`)
  }
  return lines
}
